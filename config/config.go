// Package config loads settings from YAML files, one for every environment, and
// environment variables that win over them. It is strict: a setting that is
// unknown, empty or of the wrong type is an error.
package config

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/goccy/go-yaml"
)

const (
	// None is how to write that a setting is off. It is "" after loading.
	None = "none"

	baseFile          = "config.yaml"
	defaultSelector   = "APP_ENV"
	sourceEnvironment = "environment variable"
	sourceDefault     = "default"
)

// Loader says where settings come from.
type Loader struct {
	// FS has config.yaml, with every setting, and config.<environment>.yaml with
	// what is different there. It is often an embed.FS.
	FS fs.FS
	// Default is the environment if the Selector is not set. Choose the strictest
	// one, such as production.
	Default string
	// Selector is the variable that names the environment. APP_ENV if empty.
	Selector string
	// Lookup is os.LookupEnv if nil.
	Lookup func(string) (string, bool)
}

// Validator checks what the tags of a field can't say. Load calls it with the name
// of the environment, also after other mistakes, so that all are reported at once:
// a field may still have its zero value. It may change fields, for example to clean
// up an address.
type Validator interface {
	Validate(environment string) error
}

// Result is what Load found.
type Result struct {
	Environment string
	// Settings are in the order of the struct, after the environment itself.
	Settings []Setting
}

// Setting is what to show of a setting, for example to an administrator.
type Setting struct {
	// Name is where it is in the files, such as server.port. Secrets have none.
	Name string
	// Env is the variable that wins over the files, if there is one.
	Env string
	// Value is only "set" or "not set" for a secret.
	Value  string
	Secret bool
	// Source is a file, "environment variable" or "default", and empty for a secret
	// that is not set.
	Source string
}

// Load fills dst, a pointer to a struct, from config.yaml, then the file of the
// environment, then the variables. The error names everything that is wrong in the
// last step, and never has the value of a secret.
//
// See the README for the tags.
func (l Loader) Load(dst any) (*Result, error) {
	if l.Lookup == nil {
		l.Lookup = os.LookupEnv
	}
	fields, err := fieldsOf(dst)
	if err != nil {
		return nil, err
	}

	selector := Setting{Name: "environment", Env: cmp.Or(l.Selector, defaultSelector), Value: l.Default, Source: sourceDefault}
	if env, ok := l.Lookup(selector.Env); ok {
		selector.Value, selector.Source = env, sourceEnvironment
	}
	if selector.Value == "" {
		return nil, fmt.Errorf("%s has no value", selector.Env)
	}
	if err := l.read(dst, fields, baseFile); err != nil {
		return nil, err
	}
	overlay := "config." + selector.Value + ".yaml"
	if err := l.read(dst, fields, overlay); err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrInvalid) {
			return nil, fmt.Errorf("%s is %q, but there is no %s: %w", selector.Env, selector.Value, overlay, err)
		}
		return nil, err
	}

	var errs []error
	for _, f := range fields {
		errs = append(errs, f.fromEnvironment(l.Lookup), f.check())
	}
	if v, ok := dst.(Validator); ok {
		errs = append(errs, v.Validate(selector.Value))
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}

	result := &Result{Environment: selector.Value, Settings: []Setting{selector}}
	for _, f := range fields {
		result.Settings = append(result.Settings, f.setting())
	}
	return result, nil
}

// read adds a file to dst. config.yaml must have every setting, so that nothing is
// silently zero.
func (l Loader) read(dst any, fields []*field, name string) error {
	b, err := fs.ReadFile(l.FS, name)
	if err != nil {
		return err
	}
	// Decoding skips a key without a value, says nothing about one that is missing, and
	// empties dst for a file with only comments. So first look at what is there.
	var written map[string]any
	decoder := yaml.NewDecoder(bytes.NewReader(b))
	if err = decoder.Decode(&written); errors.Is(err, io.EOF) {
		err = nil
	}
	if err == nil && !errors.Is(decoder.Decode(new(any)), io.EOF) {
		return fmt.Errorf("%s: more than one document", name)
	}
	if err == nil && len(written) > 0 {
		err = yaml.UnmarshalWithOptions(b, dst, yaml.Strict())
	}
	if err != nil {
		// Without the lines of the file: someone may have put a secret in it.
		return fmt.Errorf("%s: %s", name, yaml.FormatError(err, false, false))
	}
	var errs []error
	for _, f := range fields {
		if f.secret() {
			continue
		}
		switch found, empty := find(written, f.path); {
		case empty, !found && name == baseFile:
			errs = append(errs, fmt.Errorf("%s: %s has no value", name, f.name()))
		case found:
			f.source = name
		}
	}
	return errors.Join(errs...)
}

// find looks for a path. It is empty if the key or one above it has no value.
func find(values map[string]any, path []string) (found, empty bool) {
	for i, key := range path {
		value, ok := values[key]
		if !ok {
			return false, false
		}
		if value == nil {
			return true, true
		}
		if i < len(path)-1 {
			values, _ = value.(map[string]any)
		}
	}
	return true, false
}

// field is one setting. A secret has no path, because it is in no file.
type field struct {
	path     []string
	env      string
	oneof    []string
	none     bool
	required bool
	value    reflect.Value
	source   string
	// unread is set after a mistake that was reported.
	unread bool
}

func (f *field) secret() bool { return len(f.path) == 0 }

// name is what to call the setting in an error.
func (f *field) name() string {
	switch path := strings.Join(f.path, "."); {
	case path == "":
		return f.env
	case f.env == "":
		return path
	default:
		return path + " (" + f.env + ")"
	}
}

func (f *field) setting() Setting {
	s := Setting{Name: strings.Join(f.path, "."), Env: f.env, Secret: f.secret(), Source: f.source}
	switch {
	case !s.Secret:
		s.Value = cmp.Or(fmt.Sprint(f.value.Interface()), None)
	case f.source == "":
		s.Value = "not set"
	default:
		s.Value = "set"
	}
	return s
}

func (f *field) fromEnvironment(lookup func(string) (string, bool)) error {
	if f.env == "" {
		return nil
	}
	s, ok := lookup(f.env)
	if !ok {
		return nil
	}
	f.source = sourceEnvironment
	if strings.TrimSpace(s) == "" {
		f.unread = true
		return fmt.Errorf("%s is set to nothing: give it a value or don't set it", f.name())
	}
	if want := parse(f.value, s); want != "" {
		f.unread = true
		if f.secret() {
			return fmt.Errorf("%s must be %s", f.name(), want)
		}
		return fmt.Errorf("%s must be %s, got %q", f.name(), want, s)
	}
	return nil
}

// check looks at the final value, wherever it is from.
func (f *field) check() error {
	if f.unread {
		return nil
	}
	if f.secret() {
		if f.required && f.source == "" {
			return fmt.Errorf("%s is required", f.name())
		}
		return nil
	}
	if f.value.Kind() != reflect.String {
		return nil
	}
	switch s := f.value.String(); {
	case strings.TrimSpace(s) == "":
		return fmt.Errorf("%s is required", f.name())
	case s == None && f.none:
		f.value.SetString("")
	case s == None:
		return fmt.Errorf("%s cannot be %s", f.name(), None)
	case len(f.oneof) > 0 && !slices.Contains(f.oneof, s):
		allowed := f.oneof
		if f.none {
			allowed = append(slices.Clone(allowed), None)
		}
		return fmt.Errorf("%s must be one of %s, got %q", f.name(), strings.Join(allowed, ", "), s)
	}
	return nil
}

var durationType = reflect.TypeFor[time.Duration]()

// parse sets v from a variable, or says what it should be.
func parse(v reflect.Value, s string) (want string) {
	if v.Type() == durationType {
		d, err := time.ParseDuration(s)
		if err != nil {
			return "a duration like 15m or 1h"
		}
		v.SetInt(int64(d))
		return ""
	}
	switch {
	case v.Kind() == reflect.String:
		v.SetString(s)
	case v.Kind() == reflect.Bool:
		if s != "true" && s != "false" {
			return "true or false"
		}
		v.SetBool(s == "true")
	case v.CanInt():
		n, err := strconv.ParseInt(s, 10, v.Type().Bits())
		if err != nil {
			return "a whole number"
		}
		v.SetInt(n)
	case v.CanUint():
		n, err := strconv.ParseUint(s, 10, v.Type().Bits())
		if err != nil {
			return "a whole number, not below 0"
		}
		v.SetUint(n)
	case v.CanFloat():
		n, err := strconv.ParseFloat(s, v.Type().Bits())
		if err != nil {
			return "a number"
		}
		v.SetFloat(n)
	}
	return ""
}

// fieldsOf lists the settings of dst. A mistake in the struct is an error for its
// programmer.
func fieldsOf(dst any) ([]*field, error) {
	v := reflect.ValueOf(dst)
	if v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		return nil, fmt.Errorf("config: Load needs a pointer to a struct, got %T", dst)
	}
	var fields []*field
	envs := map[string]bool{}
	var walk func(v reflect.Value, path []string, inFile bool) error
	walk = func(v reflect.Value, path []string, inFile bool) error {
		for i := range v.NumField() {
			sf := v.Type().Field(i)
			if !sf.IsExported() {
				continue
			}
			where := v.Type().String() + "." + sf.Name
			key, _, _ := strings.Cut(sf.Tag.Get("yaml"), ",")
			inFile := inFile && key != "-"
			path := path
			if inFile {
				if key == "" {
					return fmt.Errorf("config: %s needs a yaml tag with a name, or - if it is in no file", where)
				}
				path = append(slices.Clone(path), key)
			} else {
				path = nil
			}
			if sf.Type.Kind() == reflect.Struct {
				if err := walk(v.Field(i), path, inFile); err != nil {
					return err
				}
				continue
			}
			f := &field{
				path: path, env: sf.Tag.Get("env"), oneof: strings.Fields(sf.Tag.Get("oneof")),
				none: sf.Tag.Get("none") == "ok", required: sf.Tag.Get("required") == "true", value: v.Field(i),
			}
			if f.secret() && f.env == "" {
				continue // Not a setting.
			}
			switch k := sf.Type.Kind(); {
			case k != reflect.String && k != reflect.Bool && !f.value.CanInt() && !f.value.CanUint() && !f.value.CanFloat():
				return fmt.Errorf("config: %s has the type %s, which can't be a setting", where, sf.Type)
			case k != reflect.String && (f.none || len(f.oneof) > 0):
				return fmt.Errorf("config: %s has a tag that is only for text", where)
			case f.env != "" && envs[f.env]:
				return fmt.Errorf("config: %s uses the variable %s, which another field has", where, f.env)
			}
			envs[f.env] = true
			fields = append(fields, f)
		}
		return nil
	}
	if err := walk(v.Elem(), nil, true); err != nil {
		return nil, err
	}
	return fields, nil
}
