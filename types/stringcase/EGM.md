# stringcase

## Overview
Converts names between camel, Pascal, snake, kebab and title case, keeping initialisms such as `ID` and `HTTP` intact.

See the [README](./README.md) for examples.

## Interface
- `ToCamel`, `ToPascal`, `ToSnake`, `ToKebab` and `ToTitle` use the default initialisms. [stringcase.go:ToCamel] [stringcase.go:ToPascal] [stringcase.go:ToSnake] [stringcase.go:ToKebab] [stringcase.go:ToTitle]
- `NewTokenizer(initialisms...)` creates a `Tokenizer` with its own list. [stringcase.go:NewTokenizer] [stringcase.go:Tokenizer]
- `Tokenizer` has `Camel`, `Pascal`, `Snake`, `Kebab`, `Title` and `Tokenize`. [stringcase.go:Tokenizer.Camel] [stringcase.go:Tokenizer.Pascal] [stringcase.go:Tokenizer.Snake] [stringcase.go:Tokenizer.Kebab] [stringcase.go:Tokenizer.Title] [stringcase.go:Tokenizer.Tokenize]
- `Tokenize(s, initialisms)` returns lowercase words. [stringcase.go:Tokenize]
- `DefaultInitialisms` is the built-in list. [stringcase.go:DefaultInitialisms]

## Invariants
- Initialisms are case-sensitive when splitting. [stringcase.go:segment]
- When two initialisms differ only by case, output uses the first one listed. [stringcase.go:NewTokenizer]
- Camel case keeps the first word in lowercase, even when it is an initialism. [stringcase.go:Tokenizer.Camel]
- Characters other than letters and digits only separate words and are dropped. [stringcase.go:Tokenize]
- The package functions use a tokenizer built at startup; replacing `DefaultInitialisms` later does not change them, so use `NewTokenizer`. [stringcase.go:tokenizer] [stringcase.go:DefaultInitialisms]

## Side Effects
- None

## Verification
- Run from the `types` directory: `go test ./stringcase`
