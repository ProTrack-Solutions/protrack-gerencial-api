package generator

import (
	"reflect"
	"testing"
)

func TestWrapLabelText(t *testing.T) {
	// Fonte fictícia: cada caractere mede 1
	measure := func(s string) float64 { return float64(len([]rune(s))) }

	cases := []struct {
		text  string
		width float64
		lines int
		want  []string
	}{
		{"Camiseta", 10, 1, []string{"Camiseta"}},
		{"Camiseta Básica Azul", 10, 1, []string{"Camiset..."}},
		{"Camiseta Básica Azul", 12, 2, []string{"Camiseta", "Básica Azul"}},
		{"Camiseta Básica Azul Marinho", 12, 2, []string{"Camiseta", "Básica Az..."}},
		{"Paralelepípedo", 8, 2, []string{"Paral..."}},
		{"abc", 1, 1, []string{""}},
	}
	for _, c := range cases {
		if got := wrapLabelText(c.text, c.width, c.lines, measure); !reflect.DeepEqual(got, c.want) {
			t.Errorf("wrapLabelText(%q, %v, %d) = %q, esperava %q", c.text, c.width, c.lines, got, c.want)
		}
	}
}
