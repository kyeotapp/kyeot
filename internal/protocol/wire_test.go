package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const wireFile = "testdata/wire.json"

// wire.json names every field of every message struct here; the app compares its TypeScript types with a copy.
// After a field change: WIRE_UPDATE=1 go test ./internal/protocol -run TestWireShape
func TestWireShape(t *testing.T) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(wireShapes(t)); err != nil {
		t.Fatal(err)
	}
	got := buf.Bytes()
	if os.Getenv("WIRE_UPDATE") != "" {
		if err := os.WriteFile(wireFile, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(wireFile)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s is stale: WIRE_UPDATE=1 go test ./internal/protocol -run TestWireShape", wireFile)
	}
}

// wireShapes reads the package source, so a new struct cannot be left out. A key ends in ? when omitempty can drop the field.
func wireShapes(t *testing.T) map[string]map[string]string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	structs := map[string]*ast.StructType{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			if f, ok := decl.(*ast.FuncDecl); ok && f.Recv != nil && (f.Name.Name == "MarshalJSON" || f.Name.Name == "MarshalText") {
				t.Fatalf("%s: %s hides the real JSON shape from this test", name, f.Name.Name)
			}
			gen, ok := decl.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range gen.Specs {
				if spec, ok := spec.(*ast.TypeSpec); ok {
					if s, ok := spec.Type.(*ast.StructType); ok {
						structs[spec.Name.Name] = s
					}
				}
			}
		}
	}
	shapes := map[string]map[string]string{}
	for name, s := range structs {
		shapes[name] = map[string]string{}
		for _, f := range s.Fields.List {
			if f.Tag == nil || len(f.Names) != 1 {
				t.Fatalf("%s: every field needs its own name and json tag", name)
			}
			tag := reflect.StructTag(strings.Trim(f.Tag.Value, "`")).Get("json")
			key, options, _ := strings.Cut(tag, ",")
			if key == "-" {
				continue
			}
			if key == "" || (options != "" && options != "omitempty") {
				t.Fatalf("%s.%s: json tag %q is not understood here", name, f.Names[0].Name, tag)
			}
			kind, err := wireKind(f.Type, structs)
			if err != nil {
				t.Fatalf("%s.%s: %v", name, f.Names[0].Name, err)
			}
			if options == "omitempty" {
				key += "?"
				kind = strings.TrimSuffix(kind, " | null")
			}
			shapes[name][key] = kind
		}
	}
	return shapes
}

// wireKind writes a Go type the way TypeScript does. json.RawMessage is any. A nil slice is sent as null; this does not show it.
func wireKind(e ast.Expr, structs map[string]*ast.StructType) (string, error) {
	switch e := e.(type) {
	case *ast.Ident:
		switch e.Name {
		case "string":
			return "string", nil
		case "bool":
			return "boolean", nil
		case "int", "int64", "float64":
			return "number", nil
		}
		if structs[e.Name] != nil {
			return e.Name, nil
		}
	case *ast.StarExpr:
		kind, err := wireKind(e.X, structs)
		return kind + " | null", err
	case *ast.ArrayType:
		kind, err := wireKind(e.Elt, structs)
		if err == nil && e.Len == nil && !strings.Contains(kind, "|") {
			return kind + "[]", nil
		}
	case *ast.MapType:
		key, _ := e.Key.(*ast.Ident)
		kind, err := wireKind(e.Value, structs)
		if err == nil && key != nil && key.Name == "string" && !strings.Contains(kind, "|") {
			return "Record<string, " + kind + ">", nil
		}
	case *ast.SelectorExpr:
		if x, ok := e.X.(*ast.Ident); ok && x.Name == "json" && e.Sel.Name == "RawMessage" {
			return "any", nil
		}
	}
	return "", errors.New("wireKind does not know this type")
}
