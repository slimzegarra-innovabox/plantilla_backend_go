// Package assert contiene las comprobaciones que usan las pruebas de application,
// escritas solo con la biblioteca estándar: application no admite librerías externas,
// tampoco en sus _test.go (CLAUDE.md §4, ADR 0008).
//
// Cada función marca la prueba como fallida y sigue. Para detenerla, usar require.
package assert

import (
	"cmp"
	"errors"
	"fmt"
	"reflect"
	"testing"
)

func fail(t testing.TB, msg []any, format string, args ...any) bool {
	t.Helper()
	text := fmt.Sprintf(format, args...)
	if len(msg) > 0 {
		if f, ok := msg[0].(string); ok && len(msg) > 1 {
			text += "\n" + fmt.Sprintf(f, msg[1:]...)
		} else {
			text += "\n" + fmt.Sprint(msg...)
		}
	}
	t.Error(text)
	return false
}

// Equal comprueba que want y got son iguales, incluido su tipo.
func Equal(t testing.TB, want, got any, msg ...any) bool {
	t.Helper()
	if !reflect.DeepEqual(want, got) {
		return fail(t, msg, "distintos:\n  se esperaba: %#v\n  se obtuvo:   %#v", want, got)
	}
	return true
}

// EqualValues compara dos números enteros aunque su tipo sea distinto.
func EqualValues[A, B ~int | ~int32 | ~int64](t testing.TB, want A, got B, msg ...any) bool {
	t.Helper()
	return Equal(t, int64(want), int64(got), msg...)
}

// Same comprueba que son el mismo puntero, también dentro de una interfaz.
func Same(t testing.TB, want, got any, msg ...any) bool {
	t.Helper()
	if want != got {
		return fail(t, msg, "se esperaba el mismo puntero: %#v y %#v", want, got)
	}
	return true
}

// True comprueba que la condición se cumple.
func True(t testing.TB, got bool, msg ...any) bool {
	t.Helper()
	if !got {
		return fail(t, msg, "se esperaba true")
	}
	return true
}

// False comprueba que la condición no se cumple.
func False(t testing.TB, got bool, msg ...any) bool {
	t.Helper()
	if got {
		return fail(t, msg, "se esperaba false")
	}
	return true
}

// NoError comprueba que err es nil.
func NoError(t testing.TB, err error, msg ...any) bool {
	t.Helper()
	if err != nil {
		return fail(t, msg, "error inesperado: %v", err)
	}
	return true
}

// Error comprueba que err no es nil.
func Error(t testing.TB, err error, msg ...any) bool {
	t.Helper()
	if err == nil {
		return fail(t, msg, "se esperaba un error")
	}
	return true
}

// ErrorIs comprueba que target está en la cadena de err.
func ErrorIs(t testing.TB, err, target error, msg ...any) bool {
	t.Helper()
	if !errors.Is(err, target) {
		return fail(t, msg, "se esperaba el error %q, se obtuvo: %v", target, err)
	}
	return true
}

// Zero comprueba que v es el valor cero de su tipo.
func Zero(t testing.TB, v any, msg ...any) bool {
	t.Helper()
	if rv := reflect.ValueOf(v); rv.IsValid() && !rv.IsZero() {
		return fail(t, msg, "se esperaba el valor cero, se obtuvo: %#v", v)
	}
	return true
}

// NotNil comprueba que v no es nil: tampoco un slice, mapa o puntero nil.
func NotNil(t testing.TB, v any, msg ...any) bool {
	t.Helper()
	if isNil(v) {
		return fail(t, msg, "no se esperaba nil")
	}
	return true
}

// Empty comprueba que una cadena, slice o mapa no tiene elementos.
func Empty(t testing.TB, v any, msg ...any) bool {
	t.Helper()
	if n, ok := length(v); !ok || n != 0 {
		return fail(t, msg, "se esperaba vacío, se obtuvo: %#v", v)
	}
	return true
}

// Len comprueba el número de elementos.
func Len(t testing.TB, v any, want int, msg ...any) bool {
	t.Helper()
	if n, ok := length(v); !ok || n != want {
		return fail(t, msg, "se esperaban %d elementos, se obtuvo: %#v", want, v)
	}
	return true
}

// Positive comprueba que v es mayor que cero.
func Positive[T ~int | ~int32 | ~int64 | ~float64](t testing.TB, v T, msg ...any) bool {
	t.Helper()
	if v <= 0 {
		return fail(t, msg, "se esperaba un valor positivo, se obtuvo: %v", v)
	}
	return true
}

// LessOrEqual comprueba que a <= b.
func LessOrEqual[T cmp.Ordered](t testing.TB, a, b T, msg ...any) bool {
	t.Helper()
	if a > b {
		return fail(t, msg, "se esperaba %v <= %v", a, b)
	}
	return true
}

func isNil(v any) bool {
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Invalid:
		return true
	case reflect.Chan, reflect.Func, reflect.Map, reflect.Pointer, reflect.Slice, reflect.Interface:
		return rv.IsNil()
	default:
		return false
	}
}

func length(v any) (int, bool) {
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Invalid:
		return 0, true
	case reflect.Array, reflect.Chan, reflect.Map, reflect.Slice, reflect.String:
		return rv.Len(), true
	default:
		return 0, false
	}
}
