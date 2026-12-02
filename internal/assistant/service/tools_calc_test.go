package service

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestEvaluate(t *testing.T) {
	ok := map[string]float64{
		"1 + 2 * 3":                             7,
		"(1 + 2) * 3":                           9,
		"1500 * 10%":                            150,
		"(50 - 20) / 50 * 100":                  60,
		"(50000 - 21800) / 10":                  2820,
		"2 ^ 3 ^ 2":                             512, // associativo à direita
		"-5 + 3":                                -2,
		"10,5 * 2":                              21, // vírgula como decimal
		"R$ 1250.50 x 2":                        2501,
		"100 ÷ 4":                               25,
		"250 - 250 * 15%":                       212.5,
		"((1))":                                 1,
		"  3   *   (2 + 2)  ":                   12,
		"21800 / 20 * 30":                       32700,
		"(250 * 0.9 - 120) / (250 * 0.9) * 100": 46.666666666666664,
	}
	for expr, want := range ok {
		got, err := evaluate(expr)
		if err != nil {
			t.Errorf("%q: erro %v", expr, err)
			continue
		}
		if roundTo(got, 6) != roundTo(want, 6) {
			t.Errorf("%q = %v, esperava %v", expr, got, want)
		}
	}

	bad := []string{
		"", "1 / 0", "2 +", "(1 + 2", "abc", "1 + system('rm')", "os.Exit(1)", "1;2",
		"((((((((((((((((((((((1))))))))))))))))))))))", // fundo demais
	}
	for _, expr := range bad {
		if _, err := evaluate(expr); err == nil {
			t.Errorf("%q deveria dar erro", expr)
		}
	}
}

func TestToolCalculate(t *testing.T) {
	s := newTestService(&fakeLLM{}, &fakeReports{})
	out, err := s.toolCalculate(context.Background(), uuid.New(), toolArgs{"expressao": "250 * (1 - 10%)", "descricao": "preço com desconto"})
	if err != nil {
		t.Fatal(err)
	}
	m := out.(map[string]any)
	if m["resultado"] != 225.0 || m["descricao"] != "preço com desconto" {
		t.Fatalf("resultado = %+v", m)
	}
	if _, err := s.toolCalculate(context.Background(), uuid.New(), toolArgs{}); err == nil {
		t.Fatal("sem expressão deveria dar erro")
	}
}
