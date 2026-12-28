package architecture

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// sourceFile es un archivo de producción ya analizado.
type sourceFile struct {
	path string
	loc  location
	ast  *ast.File
	// imports: nombre local → ruta de import.
	imports map[string]string
}

// checker acumula las violaciones de código (reglas S).
type checker struct {
	fset *token.FileSet
	out  []string
}

// SourceViolations aplica las reglas S a archivos de producción: ruta relativa a la raíz
// del repositorio → contenido. Los _test.go se ignoran.
func SourceViolations(files map[string]string) ([]string, error) {
	c := &checker{fset: token.NewFileSet()}
	packages := map[string][]sourceFile{}
	for name, src := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(c.fset, name, src, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		dir := path.Dir(name)
		sf := sourceFile{path: name, loc: locatePath(dir), ast: f, imports: map[string]string{}}
		for _, imp := range f.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return nil, err
			}
			local := path.Base(p)
			if imp.Name != nil {
				local = imp.Name.Name
			}
			sf.imports[local] = p
		}
		packages[dir] = append(packages[dir], sf)
	}
	for _, pkg := range packages {
		c.checkPackage(pkg)
	}
	slices.Sort(c.out)
	return c.out, nil
}

func (c *checker) report(n ast.Node, format string, args ...any) {
	pos := c.fset.Position(n.Pos())
	c.out = append(c.out, fmt.Sprintf("%s:%d: %s", pos.Filename, pos.Line, fmt.Sprintf(format, args...)))
}

func (c *checker) checkPackage(files []sourceFile) {
	loc := files[0].loc
	business := loc.module != "" && loc.module != "shared"
	for _, f := range files {
		c.checkEverywhere(f)
		if loc.layer == "application" && !loc.isTestSupport() {
			c.checkPure(f)
		}
		if business {
			c.checkNames(f)
		}
	}
	if !business || loc.isTestSupport() {
		return
	}
	switch loc.layer + "/" + loc.folder {
	case "application/model":
		c.checkModel(files)
	case "application/port":
		c.checkPorts(files)
	case "application/usecase":
		c.checkUseCases(files)
	case "infrastructure/persistence":
		c.checkPersistence(files)
	case "infrastructure/httpapi":
		c.checkContract(files)
	}
}

// calls indica si call es pkgPath.name(…), con el alias que use el archivo. Admite un
// sufijo en pkgPath porque la ruta del módulo Go cambia en cada proyecto.
func (f sourceFile) calls(call *ast.CallExpr, pkgSuffix string, names ...string) bool {
	fun := call.Fun
	switch ix := fun.(type) { // función genérica: result.Fail[T](…)
	case *ast.IndexExpr:
		fun = ix.X
	case *ast.IndexListExpr:
		fun = ix.X
	}
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	p := f.imports[id.Name]
	return (p == pkgSuffix || strings.HasSuffix(p, "/"+pkgSuffix)) && slices.Contains(names, sel.Sel.Name)
}

// checkEverywhere: S8, el esquema solo cambia por migraciones; y S7, condiciones con mapa.
func (c *checker) checkEverywhere(f sourceFile) {
	conditions := []string{"Where", "Or", "Not", "First", "Take", "Last", "Find", "Delete"}
	ast.Inspect(f.ast, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		if sel.Sel.Name == "AutoMigrate" {
			c.report(call, "S8: AutoMigrate está prohibido, el esquema solo cambia por migraciones")
		}
		if slices.Contains(conditions, sel.Sel.Name) {
			for _, a := range call.Args {
				if lit, ok := a.(*ast.CompositeLit); ok {
					if _, isMap := lit.Type.(*ast.MapType); isMap {
						c.report(call, "S7: condición de GORM con un mapa, que expande un uuid.UUID byte a byte: usar \"columna = ?\"")
					}
				}
			}
		}
		return true
	})
}

// checkPure: S1 (tiempo), S2 (goroutines, panic, init) y S3 (tags).
func (c *checker) checkPure(f sourceFile) {
	ast.Inspect(f.ast, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			if id, ok := n.Fun.(*ast.Ident); ok && id.Name == "panic" {
				c.report(n, "S2: application no usa panic, devuelve un error")
			}
		case *ast.SelectorExpr:
			clock := []string{"Now", "Since", "Until", "Sleep", "After", "AfterFunc", "Tick", "NewTimer", "NewTicker"}
			if id, ok := n.X.(*ast.Ident); ok && f.imports[id.Name] == "time" && slices.Contains(clock, n.Sel.Name) {
				c.report(n, "S1: application no usa time.%s, el tiempo llega por el puerto Clock", n.Sel.Name)
			}
		case *ast.GoStmt:
			c.report(n, "S2: application no lanza goroutines")
		case *ast.FuncDecl:
			if n.Recv == nil && n.Name.Name == "init" {
				c.report(n, "S2: application no usa init")
			}
		case *ast.Field:
			if n.Tag != nil {
				c.report(n, "S3: application no lleva tags (json, gorm, binding…)")
			}
		}
		return true
	})
}

var hungarianInterface = regexp.MustCompile(`^I[A-Z][a-z]`)

// checkNames: S10, nombres prohibidos, y S8, el sufijo Entity es solo de persistence.
func (c *checker) checkNames(f sourceFile) {
	for _, ts := range typeSpecs(f.ast) {
		name := ts.Name.Name
		if strings.HasSuffix(name, "Impl") {
			c.report(ts, "S10: %s, un adapter se nombra por su tecnología o con el sufijo Adapter, nunca Impl", name)
		}
		if strings.HasSuffix(name, "Entity") && f.loc.folder != "persistence" {
			c.report(ts, "S8: %s, el sufijo Entity solo existe en infrastructure/persistence", name)
		}
	}
}

// checkModel: S4, los campos de un objeto de negocio son privados.
func (c *checker) checkModel(files []sourceFile) {
	for _, f := range files {
		for _, ts := range typeSpecs(f.ast) {
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				continue
			}
			for _, field := range st.Fields.List {
				if len(field.Names) == 0 {
					c.report(field, "S4: %s, un objeto de negocio no embebe otros tipos", ts.Name.Name)
				}
				for _, n := range field.Names {
					if n.IsExported() {
						c.report(n, "S4: %s.%s, los campos de un objeto de negocio son privados", ts.Name.Name, n.Name)
					}
				}
			}
		}
	}
}

// checkPorts: S10, nombres de los puertos.
func (c *checker) checkPorts(files []sourceFile) {
	for _, f := range files {
		for _, ts := range typeSpecs(f.ast) {
			if _, ok := ts.Type.(*ast.InterfaceType); !ok {
				continue
			}
			name := ts.Name.Name
			if strings.HasSuffix(name, "Interface") || strings.HasSuffix(name, "Port") || hungarianInterface.MatchString(name) {
				c.report(ts, "S10: %s, un puerto se nombra por su rol, sin I, Interface ni Port", name)
			}
		}
	}
}

// checkUseCases: S5 (un struct XxxUseCase por archivo con un único método público Execute
// de firma fija) y S6 (un error desconocido no se convierte en fallo de negocio).
func (c *checker) checkUseCases(files []sourceFile) {
	methods := map[string][]*ast.FuncDecl{}
	signatures := map[*ast.FuncDecl]bool{}
	for _, f := range files {
		for _, d := range f.ast.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || !fn.Name.IsExported() {
				continue
			}
			if fn.Recv == nil {
				if !strings.HasPrefix(fn.Name.Name, "New") || !strings.HasSuffix(fn.Name.Name, "UseCase") {
					c.report(fn, "S5: %s, usecase solo exporta constructores NewXxxUseCase", fn.Name.Name)
				}
				continue
			}
			recv := receiverName(fn)
			methods[recv] = append(methods[recv], fn)
			signatures[fn] = f.isExecuteSignature(fn.Type)
		}
		c.checkUnknownErrors(f)
	}
	for _, f := range files {
		count := 0
		for _, ts := range typeSpecs(f.ast) {
			name := ts.Name.Name
			if !ts.Name.IsExported() {
				continue
			}
			if _, ok := ts.Type.(*ast.StructType); !ok || !strings.HasSuffix(name, "UseCase") {
				c.report(ts, "S5: %s, usecase solo exporta structs XxxUseCase", name)
				continue
			}
			if count++; count > 1 {
				c.report(ts, "S5: %s, un archivo por caso de uso", name)
			}
			if ms := methods[name]; len(ms) != 1 || ms[0].Name.Name != "Execute" {
				c.report(ts, "S5: %s, un caso de uso tiene un único método público: Execute", name)
			} else if !signatures[ms[0]] {
				c.report(ms[0], "S5: %s.Execute, la firma es (ctx context.Context, x T) (result.Result[U], error)", name)
			}
		}
	}
}

func (f sourceFile) isSelector(e ast.Expr, pkgSuffix, name string) bool {
	sel, ok := e.(*ast.SelectorExpr)
	return ok && f.calls(&ast.CallExpr{Fun: sel}, pkgSuffix, name)
}

func (f sourceFile) isExecuteSignature(ft *ast.FuncType) bool {
	if ft.Params.NumFields() != 2 || ft.Results.NumFields() != 2 {
		return false
	}
	res, ok := ft.Results.List[0].Type.(*ast.IndexExpr)
	if !ok || !f.isSelector(res.X, "application/result", "Result") {
		return false
	}
	last, ok := ft.Results.List[len(ft.Results.List)-1].Type.(*ast.Ident)
	return ok && last.Name == "error" && f.isSelector(ft.Params.List[0].Type, "context", "Context")
}

// checkUnknownErrors busca `if err != nil { … result.Fail(…) }`.
func (c *checker) checkUnknownErrors(f sourceFile) {
	ast.Inspect(f.ast, func(n ast.Node) bool {
		ifs, ok := n.(*ast.IfStmt)
		if !ok || !comparesErrorToNil(ifs.Cond) {
			return true
		}
		ast.Inspect(ifs.Body, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok && f.calls(call, "application/result", "Fail") {
				c.report(call, "S6: un error se propaga con result.FromError, nunca con result.Fail")
			}
			return true
		})
		return true
	})
}

func comparesErrorToNil(cond ast.Expr) bool {
	found := false
	ast.Inspect(cond, func(n ast.Node) bool {
		if b, ok := n.(*ast.BinaryExpr); ok && b.Op == token.NEQ {
			x, okX := b.X.(*ast.Ident)
			y, okY := b.Y.(*ast.Ident)
			if okX && okY && y.Name == "nil" && (x.Name == "err" || strings.HasSuffix(x.Name, "Err")) {
				found = true
			}
		}
		return true
	})
	return found
}

// checkPersistence: S7, la conexión guardada en el adapter solo se usa a través de
// sharedpersistence.DB(ctx, a.db), que respeta la transacción y el context.
//
// También marca un parámetro pegado a un paréntesis, `(?` o `(@nombre`: ahí GORM expande
// un uuid.UUID en 16 parámetros.
func (c *checker) checkPersistence(files []sourceFile) {
	for _, f := range files {
		ast.Inspect(f.ast, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING && gluedParameter.MatchString(lit.Value) {
				c.report(lit, "S7: parámetro pegado a un paréntesis, GORM expande un uuid.UUID byte a byte: usar IN ? o los métodos de GORM")
			}
			return true
		})
	}
	var fields []string
	for _, f := range files {
		for _, ts := range typeSpecs(f.ast) {
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				continue
			}
			for _, field := range st.Fields.List {
				star, ok := field.Type.(*ast.StarExpr)
				if !ok || !f.isSelector(star.X, "gorm.io/gorm", "DB") {
					continue
				}
				if len(field.Names) == 0 {
					c.report(field, "S7: %s embebe *gorm.DB, debe ser un campo privado", ts.Name.Name)
				}
				for _, n := range field.Names {
					if n.IsExported() {
						c.report(n, "S7: %s.%s, la conexión es un campo privado", ts.Name.Name, n.Name)
					}
					fields = append(fields, n.Name)
				}
			}
		}
	}
	for _, f := range files {
		allowed := map[ast.Expr]bool{}
		ast.Inspect(f.ast, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr: // se visita antes que sus argumentos
				if f.calls(n, "shared/infrastructure/persistence", "DB") {
					for _, a := range n.Args {
						allowed[a] = true
					}
				}
			case *ast.SelectorExpr:
				if slices.Contains(fields, n.Sel.Name) && !allowed[n] {
					c.report(n, "S7: %s se usa directamente, debe ser sharedpersistence.DB(ctx, …)", n.Sel.Name)
				}
			}
			return true
		})
	}
}

var gluedParameter = regexp.MustCompile(`\([?@]`)

var (
	snakeCase = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)
	camelCase = regexp.MustCompile(`^[a-z][a-zA-Z0-9]*$`)
)

// checkContract: S9, cada campo de un Request o Response declara su nombre público y
// ningún id numérico sale por HTTP.
func (c *checker) checkContract(files []sourceFile) {
	for _, f := range files {
		for _, ts := range typeSpecs(f.ast) {
			name := ts.Name.Name
			response := strings.HasSuffix(name, "Response")
			st, ok := ts.Type.(*ast.StructType)
			if !ok || (!response && !strings.HasSuffix(name, "Request")) {
				continue
			}
			for _, field := range st.Fields.List {
				c.checkContractField(name, field, response)
			}
		}
	}
}

func (c *checker) checkContractField(owner string, field *ast.Field, response bool) {
	var tag reflect.StructTag
	if field.Tag != nil {
		raw, err := strconv.Unquote(field.Tag.Value)
		if err != nil {
			c.report(field, "S9: %s, tag inválido", owner)
			return
		}
		tag = reflect.StructTag(raw)
	}
	jsonName, _, _ := strings.Cut(tag.Get("json"), ",")
	formName, _, _ := strings.Cut(tag.Get("form"), ",")
	switch {
	case jsonName == "" && (response || formName == ""):
		c.report(field, "S9: %s, cada campo declara su nombre con un tag json (o form en un query)", owner)
	case jsonName != "" && jsonName != "-" && !snakeCase.MatchString(jsonName):
		c.report(field, "S9: %s, %q debe estar en snake_case", owner, jsonName)
	case jsonName == "" && !camelCase.MatchString(formName):
		c.report(field, "S9: %s, el query param %q debe estar en camelCase", owner, formName)
	}
	if id, ok := field.Type.(*ast.Ident); ok && (jsonName == "id" || strings.HasSuffix(jsonName, "_id")) &&
		(strings.HasPrefix(id.Name, "int") || strings.HasPrefix(id.Name, "uint")) {
		c.report(field, "S9: %s, %q es un id numérico, el contrato solo expone uuid", owner, jsonName)
	}
}

func typeSpecs(f *ast.File) []*ast.TypeSpec {
	var out []*ast.TypeSpec
	for _, d := range f.Decls {
		if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.TYPE {
			for _, s := range g.Specs {
				if ts, ok := s.(*ast.TypeSpec); ok {
					out = append(out, ts)
				}
			}
		}
	}
	return out
}

func receiverName(fn *ast.FuncDecl) string {
	t := fn.Recv.List[0].Type
	if star, ok := t.(*ast.StarExpr); ok {
		t = star.X
	}
	if id, ok := t.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}
