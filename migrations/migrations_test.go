// Package migrations só existe para validar os arquivos SQL desta pasta no CI.
package migrations

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"testing"
)

var fileName = regexp.MustCompile(`^(\d{6})_[a-z0-9_]+\.(up|down)\.sql$`)

// TestMigrationsSequence quebra o CI quando duas branches criam migrações com o
// mesmo número (ex.: duas 000069). O CI do PR roda sobre o merge com a base,
// então o conflito aparece no PR, antes de chegar ao banco. Para corrigir,
// renumere a migração da sua branch para depois da última da base.
func TestMigrationsSequence(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}

	type pair struct{ up, down []string }
	versions := map[int]*pair{}

	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || name == "migrations_test.go" {
			continue
		}
		m := fileName.FindStringSubmatch(name)
		if m == nil {
			t.Errorf("nome fora do padrão NNNNNN_descricao.(up|down).sql: %s", name)
			continue
		}
		v, _ := strconv.Atoi(m[1])
		if versions[v] == nil {
			versions[v] = &pair{}
		}
		if m[2] == "up" {
			versions[v].up = append(versions[v].up, name)
		} else {
			versions[v].down = append(versions[v].down, name)
		}
	}

	nums := make([]int, 0, len(versions))
	for v, p := range versions {
		nums = append(nums, v)
		if len(p.up) > 1 || len(p.down) > 1 {
			t.Errorf("versão %06d duplicada (renumere a da sua branch): %v %v", v, p.up, p.down)
		}
		if len(p.up) == 0 || len(p.down) == 0 {
			t.Errorf("versão %06d precisa de .up.sql e .down.sql: %v %v", v, p.up, p.down)
		}
	}
	sort.Ints(nums)

	for i, v := range nums {
		if v != i+1 {
			t.Errorf("sequência quebrada: esperava %06d, encontrei %06d", i+1, v)
			break
		}
	}

	if t.Failed() {
		fmt.Printf("última versão: %06d\n", nums[len(nums)-1])
	}
}
