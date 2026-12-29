# protrack-api

## Migrations

As migrations ficam em `migrations/` e são aplicadas com o
[goose](https://github.com/pressly/goose) antes de a API subir.

```sh
go run ./cmd/migrate create nome_da_migration  # cria o arquivo com timestamp
go run ./cmd/migrate                           # aplica as pendentes
```

- Sempre crie pelo comando: o timestamp evita conflito de número entre branches.
- Migrations mergeadas fora de ordem também são aplicadas. Se uma depende de
  outra, a dependência precisa ser mergeada antes.
- Não edite uma migration que já foi aplicada; crie uma nova.
- Blocos com `$$` (functions, `DO`) ficam entre `-- +goose StatementBegin` e
  `-- +goose StatementEnd`.

## License

This project is made available for portfolio and educational purposes. 
The code is licensed under the **CC BY-NC 4.0** license.

**Legal Notice:** The use of this code for commercial purposes, resale, or 
integration into profit-making products is strictly prohibited without 
prior written authorization from the author. Feel free to study, learn from, 
and use parts of this code for your personal development!
