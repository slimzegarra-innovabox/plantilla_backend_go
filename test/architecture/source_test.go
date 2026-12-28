package architecture_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"myapp.v1.0.0/test/architecture"
)

// TestSourceRules aplica las reglas S al código real del repositorio.
func TestSourceRules(t *testing.T) {
	root := filepath.Dir(strings.TrimSpace(goList(t, "env", "GOMOD")))
	files := map[string]string{}
	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
				return err
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, path)
			files[filepath.ToSlash(rel)] = string(src)
			return err
		})
		require.NoError(t, err)
	}
	require.NotEmpty(t, files)

	violations, err := architecture.SourceViolations(files)

	require.NoError(t, err)
	assert.Empty(t, violations, "violaciones de las reglas de código (CLAUDE.md §4):\n%s", strings.Join(violations, "\n"))
}

// TestSourceRulesDetectViolations prueba que cada regla detecta lo que debe, y que no
// marca la forma correcta.
func TestSourceRulesDetectViolations(t *testing.T) {
	const (
		model       = "internal/orders/application/model/order.go"
		dto         = "internal/orders/application/dto/order.go"
		port        = "internal/orders/application/port/order.go"
		usecase     = "internal/orders/application/usecase/create_order.go"
		persistence = "internal/orders/infrastructure/persistence/order.go"
		httpapi     = "internal/orders/infrastructure/httpapi/order.go"

		ucImports = "import (\n\"context\"\n\"mod/internal/shared/application/result\"\n)\n"
		ucType    = "type CreateOrderUseCase struct{}\n"
		ucExecute = "func (uc *CreateOrderUseCase) Execute(ctx context.Context, cmd int) (result.Result[int], error) "
		dbImports = "import (\n\"gorm.io/gorm\"\nsharedpersistence \"mod/internal/shared/infrastructure/persistence\"\n)\n" +
			"type A struct{ db *gorm.DB }\n"
	)
	tests := map[string]struct {
		path, src, wantRule string // wantRule vacío: el código es correcto
	}{
		"S1 time.Now":           {model, "import \"time\"\nfunc f() time.Time { return time.Now() }", "S1"},
		"S1 con alias":          {model, "import tm \"time\"\nvar f = tm.Now", "S1"},
		"S1 en shared":          {"internal/shared/application/dto/a.go", "import \"time\"\nvar x = time.Now()", "S1"},
		"S1 tiempo por valor":   {model, "import \"time\"\nfunc f(now time.Time) time.Time { return now.Add(time.Hour) }", ""},
		"S1 en infraestructura": {persistence, "import \"time\"\nfunc f() time.Time { return time.Now() }", ""},

		"S2 panic":     {usecase, "func f() { panic(1) }", "S2"},
		"S2 goroutine": {usecase, "func f() { go f() }", "S2"},
		"S2 init":      {dto, "func init() {}", "S2"},

		"S3 tag json": {dto, "type A struct { N string `json:\"n\"` }", "S3"},
		"S3 sin tag":  {dto, "type A struct { N string }", ""},

		"S4 campo público": {model, "type Order struct { Name string }", "S4"},
		"S4 embebido":      {model, "type Order struct { base }", "S4"},
		"S4 privado":       {model, "type Order struct { name string }", ""},

		"S5 correcto":            {usecase, ucImports + ucType + ucExecute + "{ return result.Ok(1), nil }", ""},
		"S5 otro método":         {usecase, ucImports + ucType + ucExecute + "{ return result.Ok(1), nil }\nfunc (uc *CreateOrderUseCase) Run() {}", "S5"},
		"S5 sin Execute":         {usecase, ucType, "S5"},
		"S5 firma":               {usecase, ucType + "func (uc *CreateOrderUseCase) Execute() error { return nil }", "S5"},
		"S5 Service":             {usecase, "type OrderService struct{}", "S5"},
		"S5 interfaz":            {usecase, "type CreateOrder interface{ Execute() }", "S5"},
		"S5 función exportada":   {usecase, "func CreateOrder() {}", "S5"},
		"S5 constructor":         {usecase, "func NewCreateOrderUseCase() {}", ""},
		"S5 auxiliares":          {usecase, "type page struct{}\nfunc helper() {}", ""},
		"S6 error como fallo":    {usecase, ucImports + "func f(err error) { if err != nil { _ = result.Fail[int](result.Notification{}) } }", "S6"},
		"S6 FromError":           {usecase, ucImports + "func f(err error) { if err != nil { _, _ = result.FromError[int](err) } }", ""},
		"S6 fallo de validación": {usecase, ucImports + "func f(ok bool) { if !ok { _ = result.Fail[int](result.Notification{}) } }", ""},

		"S7 a.db directo":       {persistence, dbImports + "func (a *A) f() { a.db.Find(nil) }", "S7"},
		"S7 a.db copiado":       {persistence, dbImports + "func (a *A) f() { db := a.db; _ = db }", "S7"},
		"S7 correcto":           {persistence, dbImports + "func (a *A) f() { sharedpersistence.DB(nil, a.db).Find(nil) }\nfunc n(db *gorm.DB) *A { return &A{db: db} }", ""},
		"S7 embebido":           {persistence, "import \"gorm.io/gorm\"\ntype A struct{ *gorm.DB }", "S7"},
		"S7 mapa en Where":      {persistence, "func f(db D) { db.Where(map[string]any{\"uuid\": 1}) }", "S7"},
		"S7 mapa Updates":       {persistence, "func f(db D) { db.Where(\"uuid = ?\", 1).Updates(map[string]any{\"a\": 1}) }", ""},
		"S7 IN (?)":             {persistence, "func f(db D) { db.Where(\"uuid IN (?)\", 1) }", "S7"},
		"S7 VALUES (?":          {persistence, "func f(db D) { db.Exec(`INSERT INTO a (uuid) VALUES (?)`, 1) }", "S7"},
		"S7 IN ?":               {persistence, "func f(db D) { db.Where(\"uuid IN ?\", 1) }", ""},
		"S8 AutoMigrate":        {"cmd/api/main.go", "func f(db D) { db.AutoMigrate(nil) }", "S8"},
		"S8 Entity en dto":      {dto, "type OrderEntity struct{}", "S8"},
		"S8 Entity en su sitio": {persistence, "type OrderEntity struct{}", ""},

		"S9 sin tag":        {httpapi, "type OrderResponse struct { Name string }", "S9"},
		"S9 camelCase":      {httpapi, "type OrderResponse struct { Name string `json:\"orderName\"` }", "S9"},
		"S9 id numérico":    {httpapi, "type OrderResponse struct { ID int64 `json:\"id\"` }", "S9"},
		"S9 query en snake": {httpapi, "type ListOrdersRequest struct { S string `form:\"order_status\"` }", "S9"},
		"S9 correcto":       {httpapi, "type OrderResponse struct { N string `json:\"order_name\"` }\ntype ListOrdersRequest struct { S string `form:\"orderStatus\"` }", ""},

		"S10 Impl":            {persistence, "type OrderRepositoryImpl struct{}", "S10"},
		"S10 prefijo I":       {port, "type IOrderRepository interface{}", "S10"},
		"S10 sufijo Port":     {port, "type OrderRepositoryPort interface{}", "S10"},
		"S10 nombre correcto": {port, "type InvoiceRepository interface{}", ""},

		"los _test.go no se analizan": {"internal/orders/application/model/order_test.go", "import \"time\"\nvar x = time.Now()", ""},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := architecture.SourceViolations(map[string]string{tt.path: "package p\n" + tt.src})
			require.NoError(t, err)
			if tt.wantRule == "" {
				assert.Empty(t, got)
				return
			}
			require.Len(t, got, 1, "%v", got)
			assert.Contains(t, got[0], ": "+tt.wantRule+":")
		})
	}
}
