package assert_test

import (
	"errors"
	"fmt"
	"testing"

	"myapp.v1.0.0/internal/shared/application/testkit/assert"
)

// recorder captura los fallos en lugar de marcar la prueba real.
type recorder struct {
	testing.TB
	failed bool
}

func (r *recorder) Helper()      {}
func (r *recorder) Error(...any) { r.failed = true }

// Una comprobación que nunca falla no demostraría nada: cada una se prueba en los dos sentidos.
func TestAssertionsPassAndFail(t *testing.T) {
	target := errors.New("x")
	a, b := 1, 1
	tests := map[string]struct{ good, bad func(testing.TB) bool }{
		"Equal": {
			func(t testing.TB) bool { return assert.Equal(t, []int{1}, []int{1}) },
			func(t testing.TB) bool { return assert.Equal(t, 1, int64(1)) },
		},
		"EqualValues": {
			func(t testing.TB) bool { return assert.EqualValues(t, 1, int64(1)) },
			func(t testing.TB) bool { return assert.EqualValues(t, 1, int64(2)) },
		},
		"Same": {
			func(t testing.TB) bool { return assert.Same(t, &a, &a) },
			func(t testing.TB) bool { return assert.Same(t, &a, &b) },
		},
		"True": {
			func(t testing.TB) bool { return assert.True(t, true) },
			func(t testing.TB) bool { return assert.True(t, false, "caso %d", 1) },
		},
		"False": {
			func(t testing.TB) bool { return assert.False(t, false) },
			func(t testing.TB) bool { return assert.False(t, true) },
		},
		"NoError": {
			func(t testing.TB) bool { return assert.NoError(t, nil) },
			func(t testing.TB) bool { return assert.NoError(t, target) },
		},
		"Error": {
			func(t testing.TB) bool { return assert.Error(t, target) },
			func(t testing.TB) bool { return assert.Error(t, nil) },
		},
		"ErrorIs": {
			func(t testing.TB) bool { return assert.ErrorIs(t, fmt.Errorf("y: %w", target), target) },
			func(t testing.TB) bool { return assert.ErrorIs(t, nil, target) },
		},
		"Zero": {
			func(t testing.TB) bool { return assert.Zero(t, struct{ A int }{}) },
			func(t testing.TB) bool { return assert.Zero(t, 1) },
		},
		"NotNil": {
			func(t testing.TB) bool { return assert.NotNil(t, []int{}) },
			func(t testing.TB) bool { return assert.NotNil(t, []int(nil)) },
		},
		"Empty": {
			func(t testing.TB) bool { return assert.Empty(t, "") },
			func(t testing.TB) bool { return assert.Empty(t, []int{1}) },
		},
		"Len": {
			func(t testing.TB) bool { return assert.Len(t, []int{1}, 1) },
			func(t testing.TB) bool { return assert.Len(t, []int{1}, 2) },
		},
		"Positive": {
			func(t testing.TB) bool { return assert.Positive(t, 1) },
			func(t testing.TB) bool { return assert.Positive(t, 0) },
		},
		"LessOrEqual": {
			func(t testing.TB) bool { return assert.LessOrEqual(t, 1, 1) },
			func(t testing.TB) bool { return assert.LessOrEqual(t, 2, 1) },
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			ok, ko := &recorder{TB: t}, &recorder{TB: t}
			if !tt.good(ok) || ok.failed {
				t.Error("falló un caso correcto")
			}
			if tt.bad(ko) || !ko.failed {
				t.Error("aceptó un caso incorrecto")
			}
		})
	}
}
