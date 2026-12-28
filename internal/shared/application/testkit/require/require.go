// Package require ofrece las comprobaciones de assert que detienen la prueba al fallar:
// se usa cuando lo que sigue no tiene sentido si no se cumplen.
package require

import (
	"testing"

	"myapp.v1.0.0/internal/shared/application/testkit/assert"
)

func stopUnless(t testing.TB, ok bool) {
	t.Helper()
	if !ok {
		t.FailNow()
	}
}

// NoError detiene la prueba si err no es nil.
func NoError(t testing.TB, err error, msg ...any) {
	t.Helper()
	stopUnless(t, assert.NoError(t, err, msg...))
}

// ErrorIs detiene la prueba si target no está en la cadena de err.
func ErrorIs(t testing.TB, err, target error, msg ...any) {
	t.Helper()
	stopUnless(t, assert.ErrorIs(t, err, target, msg...))
}

// True detiene la prueba si la condición no se cumple.
func True(t testing.TB, got bool, msg ...any) {
	t.Helper()
	stopUnless(t, assert.True(t, got, msg...))
}

// False detiene la prueba si la condición se cumple.
func False(t testing.TB, got bool, msg ...any) {
	t.Helper()
	stopUnless(t, assert.False(t, got, msg...))
}

// Len detiene la prueba si el número de elementos no es el esperado.
func Len(t testing.TB, v any, want int, msg ...any) {
	t.Helper()
	stopUnless(t, assert.Len(t, v, want, msg...))
}
