// Package architecture verifica las reglas estrictas del estándar (CLAUDE.md §4): las de
// dependencia (D, en este archivo) y las de código (S, en source.go).
//
// Las reglas son listas CERRADAS: lo que no está permitido de forma explícita, falla.
package architecture

import (
	"fmt"
	"slices"
	"strings"
)

// Package es lo que la prueba necesita saber de un paquete Go.
type Package struct {
	ImportPath string
	Imports    []string
	// TestImports son los imports de sus _test.go, internos y externos.
	TestImports []string
}

// stdlibInApplication es la lista cerrada de paquetes de la biblioteca estándar que
// application puede importar: valores, texto, tiempo y errores. No hay I/O, red, SQL,
// logs, JSON ni variables de entorno. Agregar uno requiere un ADR.
var stdlibInApplication = []string{
	"bytes", "cmp", "context", "errors", "fmt", "iter", "maps", "math", "regexp", "slices",
	"sort", "strconv", "strings", "time", "unicode", "unicode/utf8", "uuid",
}

// folderRule dice qué puede importar una carpeta. Las rutas son relativas al módulo e
// incluyen sus subcarpetas.
type folderRule struct {
	id       string
	own      []string // del mismo módulo
	shared   []string // de shared
	external []string // librerías externas permitidas; nil: ninguna
	// denied sustituye a external en las carpetas que integran tecnologías variadas:
	// se admite cualquier librería menos estas.
	denied []string
	// deniedStdlib son paquetes de la biblioteca estándar prohibidos en la carpeta.
	deniedStdlib []string
}

var businessFolders = map[string]folderRule{
	"application/apperr": {id: "D1", shared: []string{"application/result"}},
	"application/model":  {id: "D1", own: []string{"application/apperr"}, shared: []string{"application/result"}},
	"application/dto":    {id: "D1", own: []string{"application/model"}, shared: []string{"application/dto"}},
	"application/port": {
		id:     "D1",
		own:    []string{"application/model", "application/dto"},
		shared: []string{"application/dto"},
	},
	"application/mapper": {
		id:     "D1",
		own:    []string{"application/model", "application/dto"},
		shared: []string{"application/dto"},
	},
	"application/usecase": {
		id:     "D1",
		own:    []string{"application/apperr", "application/model", "application/dto", "application/mapper", "application/port"},
		shared: []string{"application/dto", "application/port", "application/result"},
	},
	"infrastructure/httpapi": {
		id:           "D5",
		own:          []string{"application/usecase", "application/dto"},
		shared:       []string{"application/dto", "infrastructure/httpapi"},
		external:     []string{"github.com/gin-gonic/gin"},
		deniedStdlib: []string{"database/sql"},
	},
	"infrastructure/persistence": {
		id:           "D6",
		own:          []string{"application/model", "application/port", "application/dto", "application/apperr"},
		shared:       []string{"application/dto", "infrastructure/persistence"},
		external:     []string{"gorm.io/gorm", "gorm.io/gorm/clause"},
		deniedStdlib: []string{"net/http"},
	},
	"infrastructure/messaging": {
		id:  "D8",
		own: []string{"application/usecase", "application/port", "application/dto"},
		shared: []string{
			"application/dto", "infrastructure/external/asynq", "infrastructure/external/sqs",
			"infrastructure/logging", "infrastructure/outbox",
		},
		external:     []string{"github.com/hibiken/asynq"},
		deniedStdlib: []string{"database/sql"},
	},
	"infrastructure/external": {
		id:           "D8",
		own:          []string{"application/model", "application/port", "application/dto", "application/apperr"},
		shared:       []string{"application/dto", "infrastructure/external"},
		denied:       []string{"github.com/gin-gonic/gin", "gorm.io", "github.com/jackc/pgx"},
		deniedStdlib: []string{"database/sql"},
	},
	"infrastructure/file": {
		id:           "D8",
		own:          []string{"application/model", "application/port", "application/dto", "application/apperr"},
		shared:       []string{"application/dto"},
		denied:       []string{"github.com/gin-gonic/gin", "gorm.io", "github.com/jackc/pgx"},
		deniedStdlib: []string{"database/sql", "net/http"},
	},
}

// sharedApplicationFolders son las únicas carpetas de shared/application: shared no
// tiene casos de uso.
var sharedApplicationFolders = []string{"result", "port", "dto", "testkit"}

// testSupport son los paquetes que solo existen para las pruebas.
var testSupport = []string{"porttest", "testkit", "pgtest", "openapitest", "idempotencytest"}

// Violations devuelve una descripción por cada import que rompe una regla.
func Violations(modulePath string, pkgs []Package) []string {
	var out []string
	for _, p := range pkgs {
		from, ok := locate(modulePath, p.ImportPath)
		if !ok {
			continue
		}
		if msg := checkFolder(from); msg != "" {
			out = append(out, fmt.Sprintf("%s: %s", p.ImportPath, msg))
			continue
		}
		for _, imp := range p.Imports {
			if msg := check(modulePath, from, imp); msg != "" {
				out = append(out, fmt.Sprintf("%s → %s: %s", p.ImportPath, imp, msg))
			}
		}
		for _, imp := range p.TestImports {
			if msg := checkTest(modulePath, from, imp); msg != "" {
				out = append(out, fmt.Sprintf("%s (_test.go) → %s: %s", p.ImportPath, imp, msg))
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// location describe dónde está un paquete del módulo Go.
type location struct {
	module string // módulo de negocio ("shared" incluido); "" si no está en internal/
	layer  string // application | infrastructure | "" (raíz del módulo)
	folder string // carpeta dentro de la capa: usecase, httpapi, persistence…
	rel    string // ruta dentro del módulo: application/port/porttest
}

func (l location) isTestSupport() bool {
	return slices.ContainsFunc(strings.Split(l.rel, "/"), func(s string) bool { return slices.Contains(testSupport, s) })
}

func locate(modulePath, importPath string) (location, bool) {
	if importPath != modulePath && !strings.HasPrefix(importPath, modulePath+"/") {
		return location{}, false
	}
	rel := strings.TrimPrefix(strings.TrimPrefix(importPath, modulePath), "/")
	return locatePath(rel), true
}

// locatePath ubica una ruta relativa a la raíz del repositorio.
func locatePath(rel string) location {
	var loc location
	parts := strings.Split(rel, "/")
	if len(parts) >= 2 && parts[0] == "internal" {
		loc.module = parts[1]
		loc.rel = strings.Join(parts[2:], "/")
		if len(parts) >= 3 {
			loc.layer = parts[2]
		}
		if len(parts) >= 4 {
			loc.folder = parts[3]
		}
	}
	return loc
}

func isStdlib(imp string) bool {
	first, _, _ := strings.Cut(imp, "/")
	return !strings.Contains(first, ".")
}

// under indica si path es una de las rutas o está dentro de ella.
func under(path string, roots []string) bool {
	return slices.ContainsFunc(roots, func(r string) bool { return path == r || strings.HasPrefix(path, r+"/") })
}

// checkFolder aplica D9: solo existen las carpetas del estándar.
func checkFolder(l location) string {
	switch {
	case l.module == "" || l.rel == "":
		return ""
	case l.module == "shared":
		if l.layer == "application" && !slices.Contains(sharedApplicationFolders, l.folder) {
			return "D9: carpeta no permitida en shared/application (" + strings.Join(sharedApplicationFolders, ", ") + ")"
		}
		return ""
	}
	if _, ok := businessFolders[l.layer+"/"+l.folder]; !ok {
		return "D9: carpeta fuera del estándar (CLAUDE.md §3)"
	}
	return ""
}

func check(modulePath string, from location, imp string) string {
	to, internalImp := locate(modulePath, imp)

	if from.module == "" {
		return "" // cmd/ y otros: raíz de composición, puede importar todo
	}

	// D1/D2: application es pura. Los imports del propio módulo Go se evalúan primero: su
	// ruta puede no tener punto (p. ej. "mod/...") y se confundiría con la estándar.
	if from.layer == "application" {
		switch {
		case internalImp:
			if to.layer != "application" || (to.module != from.module && to.module != "shared") {
				return "D1/D2: application solo puede importar application del mismo módulo o de shared"
			}
		case !isStdlib(imp):
			return "D1/D2: application usa exclusivamente la biblioteca estándar de Go, sin librerías externas"
		case !from.isTestSupport() && !slices.Contains(stdlibInApplication, imp):
			return "D1/D2: paquete estándar fuera de la lista permitida en application (sin I/O, red, SQL, logs ni JSON)"
		}
	}

	if internalImp && to.module != "" {
		// D4: shared no conoce los módulos de negocio.
		if from.module == "shared" && to.module != "shared" {
			return "D4: shared no puede importar un módulo de negocio"
		}
		// D3: los módulos de negocio no se conocen entre sí.
		if from.module != "shared" && to.module != from.module && to.module != "shared" {
			return "D3: un módulo de negocio no puede importar otro (usar shared o replantear)"
		}
		// D10: el código de producción no depende del de pruebas.
		if to.isTestSupport() && !from.isTestSupport() {
			return "D10: solo las pruebas pueden importar " + to.rel
		}
	}

	if from.module == "shared" || from.rel == "" || from.isTestSupport() {
		return ""
	}
	return checkBusinessFolder(from, to, imp, internalImp)
}

// checkBusinessFolder aplica la lista cerrada de la carpeta (D1, D5, D6 y D8).
func checkBusinessFolder(from, to location, imp string, internalImp bool) string {
	key := from.layer + "/" + from.folder
	rule := businessFolders[key]
	switch {
	case internalImp && to.module == from.module:
		if to.layer+"/"+to.folder != key && !under(to.rel, rule.own) {
			return rule.id + ": " + key + " no puede importar " + to.rel
		}
	case internalImp:
		if !under(to.rel, rule.shared) {
			return rule.id + ": " + key + " no puede importar shared/" + to.rel
		}
	case isStdlib(imp):
		if under(imp, rule.deniedStdlib) {
			return rule.id + ": " + key + " no puede importar " + imp
		}
	case rule.denied != nil:
		if under(imp, rule.denied) {
			return rule.id + ": " + key + " no puede importar " + imp
		}
	case !slices.Contains(rule.external, imp):
		return rule.id + ": " + key + " no puede importar la librería " + imp
	}
	return ""
}

// checkTest aplica D11: las pruebas de application tampoco usan librerías externas ni
// infraestructura. En infraestructura, las pruebas son libres salvo por D3 y D4.
func checkTest(modulePath string, from location, imp string) string {
	if from.module == "" {
		return ""
	}
	to, internalImp := locate(modulePath, imp)
	if internalImp && to.module != "" && to.module != from.module && to.module != "shared" {
		return "D11: una prueba no puede importar otro módulo de negocio"
	}
	if from.layer != "application" {
		return ""
	}
	if internalImp && to.layer != "application" {
		return "D11: las pruebas de application no pueden importar infraestructura"
	}
	if !internalImp && !isStdlib(imp) {
		return "D11: las pruebas de application usan exclusivamente la biblioteca estándar (shared/application/testkit)"
	}
	return ""
}
