# config

Load settings from YAML files, one for every environment, and environment variables
that win over them. It is strict, so that a mistake stops the program when it starts
and not later.

```sh
go get github.com/alextanhongpin/core/config
```

```yaml
# config.yaml: every setting, with a safe default
server:
  port: 8080
  public_url: http://localhost:8080
email_provider: none
```

```yaml
# config.production.yaml: only what is different
server:
  public_url: ""   # no good default, so production needs it from PUBLIC_URL
email_provider: smtp
```

```go
//go:embed config*.yaml
var files embed.FS

type Config struct {
	Server struct {
		Port      int    `yaml:"port" env:"PORT"`
		PublicURL string `yaml:"public_url" env:"PUBLIC_URL"`
	} `yaml:"server"`
	EmailProvider string `yaml:"email_provider" env:"EMAIL_PROVIDER" oneof:"smtp fake" none:"ok"`
	Secrets       struct {
		DatabaseURL string `env:"DATABASE_URL" required:"true"`
	} `yaml:"-"`
}

var c Config
result, err := config.Loader{FS: files, Default: "production"}.Load(&c)
```

## Where a value comes from

The later one wins:

1. `config.yaml`, which must have every setting.
2. `config.<APP_ENV>.yaml`. Without `APP_ENV`, `Loader.Default` names the environment.
   The file must exist. Leave it empty if nothing is different.
   `Loader.Selector` is for another variable than `APP_ENV`.
3. The environment variable of the tag `env`.

## Tags

| Tag | Means |
| --- | --- |
| `yaml:"port"` | The key in the files. Every field needs one. Structs can be nested |
| `yaml:"-"` | In no file. A field below it that has `env` is a **secret** |
| `env:"PORT"` | The variable that wins over the files |
| `oneof:"smtp fake"` | The only values. For text |
| `none:"ok"` | `none` turns it off, and is `""` in the struct. For text |
| `required:"true"` | A secret that must be set |

A setting can be text, a boolean, a number or a `time.Duration`.

## Errors and pitfalls

- An unknown or repeated key, a wrong type, a key without a value and a second document
  in a file are errors. So are an empty text and a variable that is set to nothing.
- Everything that is wrong with variables and values is in one error, one line each.
  A mistake in a file is reported before those.
- Errors name variables and quote wrong values, but never a secret or a line of a file.
- `Load` changes the struct also if it returns an error. Don't use it then.
- Give the type of your secrets a `String` and a `GoString` method, so that a log line
  with the whole struct does not show them. This package can't do that for you.

For checks between settings, implement `Validator`. `Load` calls it last, and joins its
error with the others:

```go
func (c *Config) Validate(environment string) error {
	if environment == "production" && !strings.HasPrefix(c.Server.PublicURL, "https://") {
		return errors.New("PUBLIC_URL must be https in production")
	}
	return nil
}
```

## Showing the settings

`Result.Settings` has the final value of each setting and where it came from, for
example for a page for administrators. A secret only says `set` or `not set`.
