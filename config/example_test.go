package config_test

import (
	"fmt"
	"testing/fstest"

	"github.com/alextanhongpin/core/config"
)

func Example() {
	// Usually: //go:embed config*.yaml
	files := fstest.MapFS{
		"config.yaml":            {Data: []byte("port: 8080\nemail: none\n")},
		"config.production.yaml": {Data: []byte("email: smtp\n")},
	}
	var c struct {
		Port    int    `yaml:"port" env:"PORT"`
		Email   string `yaml:"email" env:"EMAIL_PROVIDER" oneof:"smtp fake" none:"ok"`
		Secrets struct {
			DatabaseURL string `env:"DATABASE_URL" required:"true"`
		} `yaml:"-"`
	}
	// Leave out Lookup to use the real environment.
	env := map[string]string{"PORT": "9090", "DATABASE_URL": "postgres://db"}
	result, err := config.Loader{FS: files, Default: "production", Lookup: func(key string) (string, bool) {
		v, ok := env[key]
		return v, ok
	}}.Load(&c)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(c.Port, c.Email)
	for _, s := range result.Settings {
		fmt.Printf("%s %s: %s, from %s\n", s.Name, s.Env, s.Value, s.Source)
	}
	// Output:
	// 9090 smtp
	// environment APP_ENV: production, from default
	// port PORT: 9090, from environment variable
	// email EMAIL_PROVIDER: smtp, from config.production.yaml
	//  DATABASE_URL: set, from environment variable
}
