package architecture_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"myapp.v1.0.0/test/architecture"
)

// TestDependencyRules aplica las reglas al código real del repositorio.
func TestDependencyRules(t *testing.T) {
	modulePath := goList(t, "list", "-m")
	pkgs := listPackages(t, "./internal/...", "./cmd/...")
	require.NotEmpty(t, pkgs)

	violations := architecture.Violations(strings.TrimSpace(modulePath), pkgs)

	assert.Empty(t, violations, "violaciones de las reglas de dependencia (CLAUDE.md §4):\n%s",
		strings.Join(violations, "\n"))
}

// TestRulesDetectViolations prueba que cada regla detecta lo que debe. Sin esto,
// una prueba de arquitectura que siempre pasa no demostraría nada.
func TestRulesDetectViolations(t *testing.T) {
	const m = "mod"
	tests := map[string]struct {
		from, imp string
		wantRule  string // vacío: el import está permitido
	}{
		// D1/D2
		"application → stdlib":                 {"mod/internal/example/application/usecase", "context", ""},
		"application → uuid externo":           {"mod/internal/example/application/model", "github.com/google/uuid", "D1/D2"},
		"application → gorm":                   {"mod/internal/example/application/usecase", "gorm.io/gorm", "D1/D2"},
		"application → gin":                    {"mod/internal/example/application/dto", "github.com/gin-gonic/gin", "D1/D2"},
		"application → su model":               {"mod/internal/example/application/usecase", "mod/internal/example/application/model", ""},
		"application → shared application":     {"mod/internal/example/application/usecase", "mod/internal/shared/application/result", ""},
		"application → su infraestructura":     {"mod/internal/example/application/usecase", "mod/internal/example/infrastructure/persistence", "D1/D2"},
		"application → shared infraestructura": {"mod/internal/example/application/usecase", "mod/internal/shared/infrastructure/logging", "D1/D2"},
		"shared application → gorm":            {"mod/internal/shared/application/port", "gorm.io/gorm", "D1/D2"},
		"shared application → shared infra":    {"mod/internal/shared/application/port", "mod/internal/shared/infrastructure/config", "D1/D2"},
		"application → uuid estándar":          {"mod/internal/example/application/model", "uuid", ""},
		"application → net/http":               {"mod/internal/example/application/usecase", "net/http", "D1/D2"},
		"application → database/sql":           {"mod/internal/example/application/port", "database/sql", "D1/D2"},
		"application → encoding/json":          {"mod/internal/example/application/dto", "encoding/json", "D1/D2"},
		"application → log/slog":               {"mod/internal/example/application/usecase", "log/slog", "D1/D2"},
		"application → os":                     {"mod/internal/shared/application/dto", "os", "D1/D2"},
		"porttest → testing":                   {"mod/internal/example/application/port/porttest", "testing", ""},
		"porttest → testify":                   {"mod/internal/example/application/port/porttest", "github.com/stretchr/testify/assert", "D1/D2"},
		"model → dto":                          {"mod/internal/example/application/model", "mod/internal/example/application/dto", "D1"},
		"model → port":                         {"mod/internal/example/application/model", "mod/internal/example/application/port", "D1"},
		"port → usecase":                       {"mod/internal/example/application/port", "mod/internal/example/application/usecase", "D1"},
		"mapper → port":                        {"mod/internal/example/application/mapper", "mod/internal/example/application/port", "D1"},
		"dto → shared result":                  {"mod/internal/example/application/dto", "mod/internal/shared/application/result", "D1"},
		"usecase subdividido → su carpeta":     {"mod/internal/example/application/usecase/order", "mod/internal/example/application/usecase", ""},
		// D3
		"módulo → otro módulo (infra)":  {"mod/internal/billing/infrastructure/persistence", "mod/internal/users/application/model", "D3"},
		"módulo → otro módulo (app)":    {"mod/internal/billing/application/usecase", "mod/internal/users/application/port", "D1/D2"},
		"módulo → shared":               {"mod/internal/billing/infrastructure/httpapi", "mod/internal/shared/infrastructure/httpapi", ""},
		"raíz del módulo → sus capas":   {"mod/internal/billing", "mod/internal/billing/infrastructure/persistence", ""},
		"raíz del módulo → otro módulo": {"mod/internal/billing", "mod/internal/users", "D3"},
		// D4
		"shared → módulo": {"mod/internal/shared/infrastructure/module", "mod/internal/example/application/model", "D4"},
		// D5
		"httpapi → usecase":     {"mod/internal/example/infrastructure/httpapi", "mod/internal/example/application/usecase", ""},
		"httpapi → dto":         {"mod/internal/example/infrastructure/httpapi", "mod/internal/example/application/dto", ""},
		"httpapi → persistence": {"mod/internal/example/infrastructure/httpapi", "mod/internal/example/infrastructure/persistence", "D5"},
		"httpapi → external":    {"mod/internal/example/infrastructure/httpapi", "mod/internal/example/infrastructure/external", "D5"},
		"httpapi → port":        {"mod/internal/example/infrastructure/httpapi", "mod/internal/example/application/port", "D5"},
		"httpapi → model":       {"mod/internal/example/infrastructure/httpapi", "mod/internal/example/application/model", "D5"},
		"httpapi → messaging":   {"mod/internal/example/infrastructure/httpapi", "mod/internal/example/infrastructure/messaging", "D5"},
		"httpapi → gin":         {"mod/internal/example/infrastructure/httpapi", "github.com/gin-gonic/gin", ""},
		"httpapi → gorm":        {"mod/internal/example/infrastructure/httpapi", "gorm.io/gorm", "D5"},
		"httpapi → sql":         {"mod/internal/example/infrastructure/httpapi", "database/sql", "D5"},
		// D6
		"persistence → httpapi":        {"mod/internal/example/infrastructure/persistence", "mod/internal/example/infrastructure/httpapi", "D6"},
		"persistence → shared httpapi": {"mod/internal/example/infrastructure/persistence", "mod/internal/shared/infrastructure/httpapi", "D6"},
		"persistence → gorm":           {"mod/internal/example/infrastructure/persistence", "gorm.io/gorm", ""},
		"persistence → messaging":      {"mod/internal/example/infrastructure/persistence", "mod/internal/example/infrastructure/messaging", "D6"},
		"persistence → usecase":        {"mod/internal/example/infrastructure/persistence", "mod/internal/example/application/usecase", "D6"},
		"persistence → gin":            {"mod/internal/example/infrastructure/persistence", "github.com/gin-gonic/gin", "D6"},
		// D8
		"messaging → persistence":  {"mod/internal/example/infrastructure/messaging", "mod/internal/example/infrastructure/persistence", "D8"},
		"messaging → outbox":       {"mod/internal/example/infrastructure/messaging", "mod/internal/shared/infrastructure/outbox", ""},
		"external → shared client": {"mod/internal/example/infrastructure/external", "mod/internal/shared/infrastructure/external/s3", ""},
		"external → gorm":          {"mod/internal/example/infrastructure/external", "gorm.io/gorm", "D8"},
		"file → net/http":          {"mod/internal/example/infrastructure/file", "net/http", "D8"},
		// D9
		"carpeta application/service":        {"mod/internal/example/application/service", "context", "D9"},
		"carpeta infrastructure/util":        {"mod/internal/example/infrastructure/util", "context", "D9"},
		"carpeta domain":                     {"mod/internal/example/domain", "context", "D9"},
		"carpeta shared/application/usecase": {"mod/internal/shared/application/usecase", "context", "D9"},
		// D10
		"usecase → porttest":   {"mod/internal/example/application/usecase", "mod/internal/example/application/port/porttest", "D10"},
		"persistence → pgtest": {"mod/internal/example/infrastructure/persistence", "mod/internal/shared/infrastructure/persistence/pgtest", "D10"},
		// D7
		"cmd → todo": {"mod/cmd/api", "mod/internal/example/infrastructure/persistence", ""},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got := architecture.Violations(m, []architecture.Package{{ImportPath: tt.from, Imports: []string{tt.imp}}})
			if tt.wantRule == "" {
				assert.Empty(t, got)
				return
			}
			require.Len(t, got, 1)
			assert.Contains(t, got[0], tt.wantRule)
		})
	}
}

// TestTestImportRules prueba D11: las pruebas de application tampoco usan librerías.
func TestTestImportRules(t *testing.T) {
	tests := map[string]struct {
		from, imp, wantRule string
	}{
		"application → testify":         {"mod/internal/example/application/usecase", "github.com/stretchr/testify/assert", "D11"},
		"application → testkit":         {"mod/internal/example/application/usecase", "mod/internal/shared/application/testkit/assert", ""},
		"application → porttest":        {"mod/internal/example/application/usecase", "mod/internal/example/application/port/porttest", ""},
		"application → infraestructura": {"mod/internal/example/application/usecase", "mod/internal/example/infrastructure/persistence", "D11"},
		"infraestructura → testify":     {"mod/internal/example/infrastructure/httpapi", "github.com/stretchr/testify/assert", ""},
		"infraestructura → otro módulo": {"mod/internal/example/infrastructure/httpapi", "mod/internal/users/application/dto", "D11"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got := architecture.Violations("mod", []architecture.Package{{ImportPath: tt.from, TestImports: []string{tt.imp}}})
			if tt.wantRule == "" {
				assert.Empty(t, got)
				return
			}
			require.Len(t, got, 1)
			assert.Contains(t, got[0], tt.wantRule)
		})
	}
}

// goList ejecuta el comando go desde la raíz del módulo (la prueba corre en test/architecture).
func goList(t *testing.T, args ...string) string {
	t.Helper()
	gomod, err := exec.Command("go", "env", "GOMOD").Output()
	require.NoError(t, err)

	var stderr bytes.Buffer
	cmd := exec.Command("go", args...)
	cmd.Dir = filepath.Dir(strings.TrimSpace(string(gomod)))
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	require.NoError(t, err, stderr.String())
	return string(out)
}

func listPackages(t *testing.T, patterns ...string) []architecture.Package {
	t.Helper()
	out := goList(t, append([]string{"list", "-tags", "integration", "-json=ImportPath,Imports,TestImports,XTestImports"}, patterns...)...)

	var pkgs []architecture.Package
	dec := json.NewDecoder(strings.NewReader(out))
	for {
		var p struct {
			architecture.Package
			XTestImports []string
		}
		err := dec.Decode(&p)
		if errors.Is(err, io.EOF) {
			break
		}
		require.NoError(t, err)
		p.TestImports = append(p.TestImports, p.XTestImports...)
		pkgs = append(pkgs, p.Package)
	}
	return pkgs
}
