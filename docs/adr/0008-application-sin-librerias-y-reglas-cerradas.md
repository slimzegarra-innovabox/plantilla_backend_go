# ADR 0008 — `application` sin librerías externas y reglas cerradas

- **Estado:** aceptado
- **Fecha:** 2026-12-28
- **Reemplaza a:** la desviación X2 del ADR 0001 y la versión mínima de Go del ADR 0002

## Contexto

La plantilla la usan personas y herramientas de IA. Una regla que solo está escrita se puede pasar por alto, y una excepción invita a pedir la siguiente.

- `application` admitía una librería externa (`github.com/google/uuid`) y `testify` en sus pruebas.
- La prueba de arquitectura era más permisiva que `CLAUDE.md`: `httpapi` podía importar `model` o `messaging` sin que nada fallara.
- Reglas importantes (no usar `time.Now()`, no usar `a.db` directamente, un único `Execute`) no las comprobaba nadie.

Go 1.27 incorpora el paquete `uuid` a la biblioteca estándar, y `database/sql` lo reconoce. La excepción dejó de ser necesaria.

## Decisión

1. **`application` usa exclusivamente la biblioteca estándar, sin excepciones**, también en sus `_test.go`. De la estándar, solo una lista cerrada sin I/O (`CLAUDE.md` §4.2).
2. **El paquete `uuid` estándar sustituye a `github.com/google/uuid` en todo el repositorio**, no solo en `application`: dos tipos de uuid obligarían a convertir entre ellos.
3. **`shared/application/testkit`** ofrece `assert` y `require` escritos con la biblioteca estándar.
4. **Las reglas de dependencia (D) son listas cerradas por carpeta.** Lo que no está permitido falla, incluidas las carpetas nuevas.
5. **Reglas de código (S)** comprobadas con `go/ast`, dentro de `go test`, sin otra herramienta.
6. **Ninguna regla se debilita para que un cambio pase** (`CLAUDE.md` §0).

## Consecuencias

- **La versión mínima pasa de Go 1.26 a 1.27.** El toolchain ya era de la serie 1.27, así que el CI y las imágenes no cambian por esta decisión. Un proyecto derivado no puede quedarse en 1.26.
- `uuid.NewV7()` ya no devuelve error, y `uuid.Nil` pasa a ser `uuid.Nil()`.
- El tipo estándar no implementa `driver.Valuer`. pgx y GORM lo enlazan bien en `Where("uuid = ?", id)`, en `IN` y en los structs, pero **GORM lo expande en 16 parámetros** en una condición con mapa y cuando el parámetro va pegado a un paréntesis (`IN (?)`, `VALUES (?, …)`). La regla S7 prohíbe ambas formas en los módulos.
- Hay que mantener unas 200 líneas de `testkit`.
- Las reglas S son sintácticas: detectan la forma habitual de cada error, no una evasión deliberada. Lo que no se puede comprobar está en `CLAUDE.md` §4.4 y depende de la revisión.

## Alternativas consideradas

- **Un tipo `UUID` propio en `shared/application`.** Se descartó: la biblioteca estándar ya lo ofrece.
- **`uuid` como `string`.** Se descartó: cada capa tendría que revalidarlo.
- **Un linter propio como plugin de `golangci-lint`.** Se descartó: exige compilar un binario aparte, y una prueba de Go corre en cualquier sitio.
