package service

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"

	"github.com/google/uuid"
)

// Calculadora da Bia: modelos de linguagem erram contas, então simulações
// ("e se eu der 10% de desconto?", "quanto preciso vender por dia?") são
// calculadas aqui. É um avaliador próprio e fechado: só números, + - * / ^,
// parênteses e % — nada é executado como código.

const maxExpressionLen = 300

func calcTools() []tool {
	return []tool{
		newTool(
			"calcular",
			"Calcula uma expressão matemática com precisão. Use para QUALQUER conta ou simulação (descontos, margens, metas, "+
				"diferenças, médias, 'e se...'). Pegue antes os números reais com as outras ferramentas. "+
				"Aceita + - * / ^, parênteses e % (ex.: \"1500 * 10%\", \"(50 - 20) / 50 * 100\", \"(50000 - 21800) / 10\").",
			map[string]any{
				"expressao": map[string]any{"type": "string", "description": "A conta, só com números e operadores. Use ponto como separador decimal."},
				"descricao": map[string]any{"type": "string", "description": "O que está sendo calculado, ex.: \"margem com 10% de desconto\"."},
			},
			(*Service).toolCalculate,
		),
	}
}

func (s *Service) toolCalculate(_ context.Context, _ uuid.UUID, args toolArgs) (any, error) {
	expr := args.str("expressao")
	if expr == "" {
		return nil, fmt.Errorf("informe o parâmetro 'expressao' com a conta")
	}
	value, err := evaluate(expr)
	if err != nil {
		return nil, fmt.Errorf("informe uma expressão válida: %v", err)
	}
	out := map[string]any{
		"expressao": expr,
		"resultado": roundTo(value, 4),
	}
	if d := args.str("descricao"); d != "" {
		out["descricao"] = d
	}
	return out, nil
}

func roundTo(v float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(v*p) / p
}

// evaluate calcula a expressão (descida recursiva):
//
//	expr   = term { ("+" | "-") term }
//	term   = power { ("*" | "/") power }
//	power  = unary [ "^" power ]
//	unary  = [ "+" | "-" ] postfix
//	postfix = primary [ "%" ]
//	primary = número | "(" expr ")"
func evaluate(input string) (float64, error) {
	if len(input) > maxExpressionLen {
		return 0, fmt.Errorf("expressão muito longa")
	}
	p := &calcParser{src: normalizeExpression(input)}
	v, err := p.expr()
	if err != nil {
		return 0, err
	}
	p.skipSpaces()
	if p.pos < len(p.src) {
		return 0, fmt.Errorf("caractere inesperado %q", p.src[p.pos])
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("resultado inválido")
	}
	return v, nil
}

// normalizeExpression aceita os jeitos comuns de escrever conta em português:
// "x" e "×" como multiplicação, "÷" como divisão, "R$" ignorado e vírgula como
// decimal quando não há ponto ("10,5" → 10.5).
func normalizeExpression(s string) string {
	s = strings.NewReplacer("R$", "", "×", "*", "÷", "/").Replace(s)
	s = strings.ReplaceAll(s, " x ", " * ")
	if !strings.Contains(s, ".") {
		s = strings.ReplaceAll(s, ",", ".")
	}
	return s
}

type calcParser struct {
	src   string
	pos   int
	depth int
}

func (p *calcParser) skipSpaces() {
	for p.pos < len(p.src) && unicode.IsSpace(rune(p.src[p.pos])) {
		p.pos++
	}
}

func (p *calcParser) peek() byte {
	p.skipSpaces()
	if p.pos < len(p.src) {
		return p.src[p.pos]
	}
	return 0
}

func (p *calcParser) expr() (float64, error) {
	v, err := p.term()
	if err != nil {
		return 0, err
	}
	for {
		switch p.peek() {
		case '+':
			p.pos++
			r, err := p.term()
			if err != nil {
				return 0, err
			}
			v += r
		case '-':
			p.pos++
			r, err := p.term()
			if err != nil {
				return 0, err
			}
			v -= r
		default:
			return v, nil
		}
	}
}

func (p *calcParser) term() (float64, error) {
	v, err := p.power()
	if err != nil {
		return 0, err
	}
	for {
		switch p.peek() {
		case '*':
			p.pos++
			r, err := p.power()
			if err != nil {
				return 0, err
			}
			v *= r
		case '/':
			p.pos++
			r, err := p.power()
			if err != nil {
				return 0, err
			}
			if r == 0 {
				return 0, fmt.Errorf("divisão por zero")
			}
			v /= r
		default:
			return v, nil
		}
	}
}

func (p *calcParser) power() (float64, error) {
	base, err := p.unary()
	if err != nil {
		return 0, err
	}
	if p.peek() == '^' {
		p.pos++
		exp, err := p.power() // associativo à direita: 2^3^2 = 2^9
		if err != nil {
			return 0, err
		}
		return math.Pow(base, exp), nil
	}
	return base, nil
}

func (p *calcParser) unary() (float64, error) {
	switch p.peek() {
	case '-':
		p.pos++
		v, err := p.unary()
		return -v, err
	case '+':
		p.pos++
		return p.unary()
	}
	return p.postfix()
}

func (p *calcParser) postfix() (float64, error) {
	v, err := p.primary()
	if err != nil {
		return 0, err
	}
	if p.peek() == '%' {
		p.pos++
		v /= 100
	}
	return v, nil
}

func (p *calcParser) primary() (float64, error) {
	c := p.peek()
	if c == '(' {
		p.depth++
		if p.depth > 20 {
			return 0, fmt.Errorf("parênteses demais")
		}
		p.pos++
		v, err := p.expr()
		if err != nil {
			return 0, err
		}
		if p.peek() != ')' {
			return 0, fmt.Errorf("parêntese não fechado")
		}
		p.pos++
		p.depth--
		return v, nil
	}
	start := p.pos
	for p.pos < len(p.src) && (p.src[p.pos] >= '0' && p.src[p.pos] <= '9' || p.src[p.pos] == '.') {
		p.pos++
	}
	if start == p.pos {
		if c == 0 {
			return 0, fmt.Errorf("expressão incompleta")
		}
		return 0, fmt.Errorf("caractere inesperado %q", c)
	}
	return strconv.ParseFloat(p.src[start:p.pos], 64)
}
