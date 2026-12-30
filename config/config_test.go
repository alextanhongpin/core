package config_test

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/alextanhongpin/core/config"
)

type settings struct {
	Environment string `yaml:"-"`
	Server      struct {
		Port  int           `yaml:"port" env:"PORT"`
		URL   string        `yaml:"url" env:"URL"`
		TTL   time.Duration `yaml:"ttl" env:"TTL"`
		Debug bool          `yaml:"debug" env:"DEBUG"`
		Limit struct {
			Rate float64 `yaml:"rate" env:"RATE"`
			Size uint8   `yaml:"size"`
		} `yaml:"limit"`
	} `yaml:"server"`
	Email   string `yaml:"email" env:"EMAIL" oneof:"smtp fake" none:"ok"`
	Secrets struct {
		Database string `env:"DATABASE_URL" required:"true"`
		Key      string `env:"API_KEY"`
		Pin      int    `env:"PIN"`
	} `yaml:"-"`
	_ int // Ignored.
}

func (s *settings) Validate(environment string) error {
	s.Environment = environment
	s.Server.URL = strings.TrimSuffix(s.Server.URL, "/")
	if s.Server.Port == 1 {
		return errors.New("port 1 is taken")
	}
	return nil
}

const base = `
server:
  port: 8080
  url: http://localhost
  ttl: 15m
  debug: false
  limit:
    rate: 0.5
    size: 7
email: none
`

func loader(overlay string, env map[string]string) config.Loader {
	all := map[string]string{"DATABASE_URL": "postgres://hidden"}
	maps.Copy(all, env)
	return config.Loader{
		FS:      fstest.MapFS{"config.yaml": {Data: []byte(base)}, "config.production.yaml": {Data: []byte(overlay)}, "config.local.yaml": {Data: []byte("# Nothing is different.\n")}},
		Default: "production",
		Lookup: func(key string) (string, bool) {
			v, ok := all[key]
			return v, ok
		},
	}
}

func TestLaterSourcesWin(t *testing.T) {
	var s settings
	result, err := loader("server: {port: 1234, limit: {rate: 2}}\nemail: smtp", map[string]string{"PORT": "9090", "TTL": "1h", "DEBUG": "true", "URL": "https://example.com/"}).Load(&s)
	if err != nil {
		t.Fatal(err)
	}
	if s.Server.Port != 9090 || s.Server.TTL != time.Hour || !s.Server.Debug || s.Server.URL != "https://example.com" {
		t.Errorf("a variable did not win: %+v", s)
	}
	if s.Email != "smtp" || s.Server.Limit.Rate != 2 || s.Server.Limit.Size != 7 {
		t.Errorf("the files are not merged: %+v", s)
	}
	if s.Environment != "production" || result.Environment != "production" {
		t.Error("not the default environment")
	}

	got := map[string]config.Setting{}
	for _, s := range result.Settings {
		got[s.Name+s.Env] = s
	}
	for _, want := range []config.Setting{
		{Name: "environment", Env: "APP_ENV", Value: "production", Source: "default"},
		{Name: "server.port", Env: "PORT", Value: "9090", Source: "environment variable"},
		{Name: "server.url", Env: "URL", Value: "https://example.com", Source: "environment variable"},
		{Name: "server.limit.rate", Env: "RATE", Value: "2", Source: "config.production.yaml"},
		{Name: "server.limit.size", Value: "7", Source: "config.yaml"},
		{Env: "DATABASE_URL", Value: "set", Secret: true, Source: "environment variable"},
		{Env: "API_KEY", Value: "not set", Secret: true},
	} {
		if got[want.Name+want.Env] != want {
			t.Errorf("got %+v, want %+v", got[want.Name+want.Env], want)
		}
	}
	if len(result.Settings) != 11 {
		t.Errorf("got %d settings", len(result.Settings))
	}
	if strings.Contains(fmt.Sprintf("%+v", result), "hidden") {
		t.Error("shows a secret")
	}
}

func TestEnvironment(t *testing.T) {
	var s settings
	result, err := loader("", map[string]string{"APP_ENV": "local"}).Load(&s)
	if err != nil || result.Environment != "local" || s.Email != "" {
		t.Fatalf("got %+v, %v", result, err)
	}
	if result.Settings[len(result.Settings)-4].Value != "none" {
		t.Errorf("does not say none: %+v", result.Settings)
	}

	l := loader("", map[string]string{"STAGE": "local", "APP_ENV": "nowhere"})
	l.Selector = "STAGE"
	if result, err := l.Load(&s); err != nil || result.Environment != "local" {
		t.Errorf("another selector: got %+v, %v", result, err)
	}

	for _, env := range []string{"", "staging", "../config", "."} {
		if _, err := loader("", map[string]string{"APP_ENV": env}).Load(&s); err == nil || !strings.Contains(err.Error(), "APP_ENV") {
			t.Errorf("%q: got %v", env, err)
		}
	}
	if _, err := loader("", map[string]string{"APP_ENV": "staging"}).Load(&s); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("got %v", err)
	}
}

// These say nothing, so they must not change anything either.
func TestEmptyFilesChangeNothing(t *testing.T) {
	for _, overlay := range []string{"", "# comment\n", "---\n", "{}", "server: {}", "server: {limit: {}}"} {
		var s settings
		if _, err := loader(overlay, nil).Load(&s); err != nil || s.Server.Port != 8080 || s.Server.Limit.Size != 7 {
			t.Errorf("%q: got %+v, %v", overlay, s.Server, err)
		}
	}
}

func TestLookupIsTheRealEnvironment(t *testing.T) {
	t.Setenv("APP_ENV", "local")
	t.Setenv("PORT", "4321")
	t.Setenv("DATABASE_URL", "x")
	l := loader("", nil)
	l.Lookup = nil
	var s settings
	if _, err := l.Load(&s); err != nil || s.Server.Port != 4321 {
		t.Errorf("got %d, %v", s.Server.Port, err)
	}
}

func TestFilesAreStrict(t *testing.T) {
	for name, tc := range map[string]struct{ overlay, want string }{
		"unknown key":     {"server: {prot: 1}", "prot"},
		"unknown section": {"sever: {port: 2}", "sever"},
		"a secret":        {"secrets: {database: s3cret}", "secrets"},
		"twice":           {"server:\n  port: 2\n  port: 3", "port"},
		"wrong type":      {"server: {port: s3cret}", "config.production.yaml"},
		"too big":         {"server: {limit: {size: 300}}", "config.production.yaml"},
		"no value":        {"server:\n  port:", "server.port (PORT) has no value"},
		"empty section":   {"server:", "server.port (PORT) has no value"},
		"empty text":      {`server: {url: ""}`, "server.url (URL) is required"},
		"not on the list": {"email: post", "one of smtp, fake, none"},
		"can't be none":   {"server: {url: none}", "server.url (URL) cannot be none"},
		"a list":          {"- port", "config.production.yaml"},
		"two documents":   {"email: smtp\n---\nemail: fake", "more than one document"},
		"not YAML":        {"server: [s3cret", "config.production.yaml"},
		"validator":       {"server: {port: 1}", "port 1 is taken"},
	} {
		t.Run(name, func(t *testing.T) {
			var s settings
			_, err := loader(tc.overlay, nil).Load(&s)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
			if strings.Contains(err.Error(), "s3cret") {
				t.Errorf("the error quotes the file: %v", err)
			}
		})
	}

	l := loader("", nil)
	l.FS = fstest.MapFS{"config.yaml": {Data: []byte(strings.Replace(base, "  port: 8080\n", "", 1))}, "config.production.yaml": {Data: []byte("server: {port: 2}")}}
	if _, err := l.Load(new(settings)); err == nil || !strings.Contains(err.Error(), "config.yaml: server.port") {
		t.Errorf("config.yaml may leave something out: %v", err)
	}
}

// An empty value in the file of an environment asks for a variable.
func TestVariableFillsEmptyText(t *testing.T) {
	var s settings
	if _, err := loader(`server: {url: ""}`, map[string]string{"URL": "https://example.com"}).Load(&s); err != nil {
		t.Error(err)
	}
}

func TestAllWrongVariablesAreNamedAtOnce(t *testing.T) {
	_, err := loader("server: {port: 1}", map[string]string{
		"TTL": "15", "DEBUG": "yes", "RATE": "fast", "URL": " ", "EMAIL": "post", "DATABASE_URL": "", "PIN": "s3cret",
	}).Load(new(settings))
	if err == nil {
		t.Fatal("no error")
	}
	for _, want := range []string{
		`server.ttl (TTL) must be a duration like 15m or 1h, got "15"`, `(DEBUG) must be true or false`, `(RATE) must be a number`,
		`(URL) is set to nothing`, `(EMAIL) must be one of`, `DATABASE_URL is set to nothing`, `PIN must be a whole number`, `port 1 is taken`,
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q is not in:\n%v", want, err)
		}
	}
	if n := strings.Count(err.Error(), "\n") + 1; n != 8 {
		t.Errorf("%d lines for 8 mistakes:\n%v", n, err)
	}
	if strings.Contains(err.Error(), "s3cret") {
		t.Error("the error has a secret")
	}

	l := loader("", nil)
	l.Lookup = func(string) (string, bool) { return "", false }
	if _, err := l.Load(new(settings)); err == nil || err.Error() != "DATABASE_URL is required" {
		t.Errorf("got %v", err)
	}
}

func TestWrongStructs(t *testing.T) {
	for name, tc := range map[string]struct {
		dst  any
		want string
	}{
		"nil":           {nil, "pointer to a struct"},
		"not a pointer": {settings{}, "pointer to a struct"},
		"no tag":        {&struct{ Port int }{}, "Port needs a yaml tag"},
		"list": {&struct {
			Hosts []string `yaml:"hosts"`
		}{}, "can't be a setting"},
		"none on number": {&struct {
			Port int `yaml:"port" none:"ok"`
		}{}, "only for text"},
		"variable twice": {&struct {
			A string `yaml:"a" env:"X"`
			B string `yaml:"b" env:"X"`
		}{}, "another field has"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := loader("", nil).Load(tc.dst); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("want %q, got %v", tc.want, err)
			}
		})
	}
}
