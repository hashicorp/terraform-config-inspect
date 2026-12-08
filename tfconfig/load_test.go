// Copyright IBM Corp. 2018, 2025
// SPDX-License-Identifier: MPL-2.0

package tfconfig

import (
	"encoding/json"
	"io/ioutil"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// testLoadHelper is the common testing logic for loading functions
func testLoadHelper(t *testing.T, fixturesDir string, loadFunc func(string) interface{}) {
	testDirs, err := ioutil.ReadDir(fixturesDir)
	if err != nil {
		t.Fatal(err)
	}

	for _, info := range testDirs {
		if !info.IsDir() {
			continue
		}
		t.Run(info.Name(), func(t *testing.T) {
			name := info.Name()
			path := filepath.Join(fixturesDir, name)

			wantSrc, err := ioutil.ReadFile(filepath.Join(path, name+".out.json"))
			if err != nil {
				t.Fatalf("failed to read result file: %s", err)
			}
			var want map[string]interface{}
			err = json.Unmarshal(wantSrc, &want)
			if err != nil {
				t.Fatalf("failed to parse result file: %s", err)
			}

			gotObj := loadFunc(path)
			if gotObj == nil {
				t.Fatalf("result object is nil; want a real object")
			}

			gotSrc, err := json.Marshal(gotObj)
			if err != nil {
				t.Fatalf("result is not JSON-able: %s", err)
			}
			var got map[string]interface{}
			err = json.Unmarshal(gotSrc, &got)
			if err != nil {
				t.Fatalf("failed to parse the actual result (!?): %s", err)
			}

			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("wrong result\n%s", diff)
			}
		})
	}
}

func TestLoadModule(t *testing.T) {
	testLoadHelper(t, "testdata", func(path string) interface{} {
		module, _ := LoadModule(path)
		return module
	})
}

func TestLoadModuleFromFilesystem(t *testing.T) {
	testLoadHelper(t, "testdata", func(path string) interface{} {
		fs := os.DirFS(".")
		module, _ := LoadModuleFromFilesystem(WrapFS(fs), path)
		return module
	})
}

func TestLoadStack(t *testing.T) {
	testLoadHelper(t, "testdata-stack", func(path string) interface{} {
		stack, _ := LoadStack(path)
		return stack
	})
}

func TestLoadModuleDynamicSource(t *testing.T) {
	// Terraform 1.15 allows a module's source and version to reference const
	// input variables and local values. These can't be evaluated with an empty
	// context, so the loader must fall back to the raw expression rather than
	// reporting an error.
	module, diags := LoadModule("testdata/module-dynamic-source")
	if diags.HasErrors() {
		t.Fatalf("unexpected errors: %v", diags)
	}

	cases := map[string]struct {
		source  string
		version string
	}{
		"child":   {source: "var.child_source", version: "1.0.0"},
		"sibling": {source: "local.sibling_source", version: "local.sibling_version"},
		"static":  {source: "app.terraform.io/example-org/static/aws", version: "3.0.0"},
	}

	for name, want := range cases {
		mc, exists := module.ModuleCalls[name]
		if !exists {
			t.Errorf("module call %q not found", name)
			continue
		}
		if mc.Source != want.source {
			t.Errorf("module %q source = %q, want %q", name, mc.Source, want.source)
		}
		if mc.Version != want.version {
			t.Errorf("module %q version = %q, want %q", name, mc.Version, want.version)
		}
	}
}

func TestProviderLabels(t *testing.T) {
	// Test that provider blocks with two labels are correctly parsed
	stack, diags := LoadStack("testdata-stack/provider-labels")

	if diags.HasErrors() {
		t.Fatalf("unexpected errors: %v", diags)
	}

	expectedProviders := map[string]bool{
		"aws":    true,
		"random": true,
		"null":   true,
	}

	if len(stack.RequiredProviders) != len(expectedProviders) {
		t.Errorf("expected %d required providers, got %d", len(expectedProviders), len(stack.RequiredProviders))
	}

	for providerName := range expectedProviders {
		if _, exists := stack.RequiredProviders[providerName]; !exists {
			t.Errorf("expected provider %q to be in required_providers", providerName)
		}
	}

	if awsProvider, exists := stack.RequiredProviders["aws"]; exists {
		if awsProvider.Source != "hashicorp/aws" {
			t.Errorf("expected aws provider source to be 'hashicorp/aws', got %q", awsProvider.Source)
		}
	}
}

func TestLoadProviderDynamicSource(t *testing.T) {
	// An upcoming Terraform version allows provider sources and versions to
	// reference const input variables and local values. These can't be evaluated
	// with an empty context, so the loader must fall back to the raw expression
	// rather than reporting an error.
	module, diags := LoadModule("testdata/provider-dynamic-source")
	if diags.HasErrors() {
		t.Fatalf("unexpected errors: %v", diags)
	}

	cases := map[string]struct {
		source   string
		versions []string
	}{
		"both":         {source: "var.some_source", versions: []string{"var.some_version"}},
		"only_source":  {source: "\"app.terraform.io/${var.some_source}\"", versions: []string{}},
		"only_version": {source: "bar/baz", versions: []string{"var.some_version"}},
	}

	for name, want := range cases {
		p, exists := module.RequiredProviders[name]
		if !exists {
			t.Errorf("provider requirement %q not found", name)
			continue
		}
		if p.Source != want.source {
			t.Errorf("provider %q source = %q, want %q", name, p.Source, want.source)
		}
		if !slices_equal(p.VersionConstraints, want.versions) {
			t.Errorf("provider %q version requirements = %s, want %s", name, p.VersionConstraints, want.versions)
		}
	}
}

func TestLoadResourceProvisioners(t *testing.T) {
	dir := t.TempDir()
	filename := filepath.Join(dir, "main.tf")
	src := []byte(`resource "null_resource" "example" {
  provisioner "local-exec" {
    command     = "echo ready"
    working_dir = path.module
    environment = {
      STATIC  = "value"
      DYNAMIC = self.id
    }
    when       = destroy
    on_failure = continue
  }

  provisioner "remote-exec" {
    inline = ["echo connected"]

    connection {
      type     = "ssh"
      host     = self.public_ip
      port     = 22
      password = var.password
    }
  }
}
`)
	if err := os.WriteFile(filename, src, 0600); err != nil {
		t.Fatal(err)
	}

	module, diags := LoadModule(dir)
	if diags.HasErrors() {
		t.Fatalf("unexpected errors: %v", diags)
	}

	resource := module.ManagedResources["null_resource.example"]
	if resource == nil {
		t.Fatal("resource not found")
	}
	if len(resource.Provisioners) != 2 {
		t.Fatalf("got %d provisioners, want 2", len(resource.Provisioners))
	}

	localExec := resource.Provisioners[0]
	if localExec.Type != "local-exec" || localExec.When != "destroy" || localExec.OnFailure != "continue" {
		t.Errorf("unexpected local-exec metadata: %#v", localExec)
	}
	if diff := cmp.Diff(map[string]interface{}{
		"command":     "echo ready",
		"working_dir": "path.module",
		"environment": "{\n      STATIC  = \"value\"\n      DYNAMIC = self.id\n    }",
	}, localExec.Config); diff != "" {
		t.Errorf("wrong local-exec config\n%s", diff)
	}

	remoteExec := resource.Provisioners[1]
	if remoteExec.Type != "remote-exec" || remoteExec.When != "create" || remoteExec.OnFailure != "fail" {
		t.Errorf("unexpected remote-exec metadata: %#v", remoteExec)
	}
	if diff := cmp.Diff(map[string]interface{}{
		"inline": []interface{}{"echo connected"},
	}, remoteExec.Config); diff != "" {
		t.Errorf("wrong remote-exec config\n%s", diff)
	}
	if remoteExec.Connection == nil {
		t.Fatal("remote-exec connection not found")
	}
	if diff := cmp.Diff(map[string]interface{}{
		"type":     "ssh",
		"host":     "self.public_ip",
		"port":     float64(22),
		"password": "var.password",
	}, remoteExec.Connection.Config); diff != "" {
		t.Errorf("wrong connection config\n%s", diff)
	}
	if localExec.Pos.Line != 2 || remoteExec.Pos.Line != 13 || remoteExec.Connection.Pos.Line != 16 {
		t.Errorf("wrong provisioner positions: local-exec=%d remote-exec=%d connection=%d", localExec.Pos.Line, remoteExec.Pos.Line, remoteExec.Connection.Pos.Line)
	}
}

func slices_equal(s1, s2 []string) bool {
	if len(s1) != len(s2) {
		return false
	}
	for i := range s1 {
		if s1[i] != s2[i] {
			return false
		}
	}
	return true
}
