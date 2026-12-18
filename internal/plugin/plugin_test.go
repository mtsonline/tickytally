package plugin_test

import (
	"strings"
	"testing"

	"github.com/mtsonline/tickytally/internal/auth"
	"github.com/mtsonline/tickytally/internal/plugin"
	_ "github.com/mtsonline/tickytally/plugins/all"
)

func TestRegisteredManifests(t *testing.T) {
	if len(plugin.All()) < 2 {
		t.Fatal("core and signup must be registered")
	}
	def, impl, ok := plugin.Type("signup")
	if !ok || impl == nil || def.CreatePerm != "signup.create" {
		t.Fatal("signup list type missing")
	}
}

func TestInvalidManifests(t *testing.T) {
	bad := map[string]string{
		"unknown field":         `{"id":"x","name":{"de":"x","en":"x"},"version":"1.0.0","kinds":["core"],"extra":1}`,
		"missing translation":   `{"id":"x","name":{"de":"x"},"version":"1.0.0","kinds":["core"]}`,
		"foreign permission":    `{"id":"x","name":{"de":"x","en":"x"},"version":"1.0.0","kinds":["core"],"permissions":[{"key":"core.admin","label":{"de":"a","en":"a"}}]}`,
		"undeclared createperm": `{"id":"x","name":{"de":"x","en":"x"},"version":"1.0.0","kinds":["list_type"],"list_types":[{"id":"t","label":{"de":"a","en":"a"},"create_perm":"x.create"}]}`,
		"default out of range":  `{"id":"x","name":{"de":"x","en":"x"},"version":"1.0.0","kinds":["list_type"],"permissions":[{"key":"x.create","label":{"de":"a","en":"a"}}],"list_types":[{"id":"t","label":{"de":"a","en":"a"},"create_perm":"x.create","settings":[{"key":"n","type":"integer","min":1,"max":2,"default":5,"label":{"de":"a","en":"a"}}]}]}`,
		"default list perm":     `{"id":"x","name":{"de":"x","en":"x"},"version":"1.0.0","kinds":["core"],"permissions":[{"key":"x.y","scope":"list","default":true,"label":{"de":"a","en":"a"}}]}`,
		"list create_perm":      `{"id":"x","name":{"de":"x","en":"x"},"version":"1.0.0","kinds":["list_type"],"permissions":[{"key":"x.create","scope":"list","label":{"de":"a","en":"a"}}],"list_types":[{"id":"t","label":{"de":"a","en":"a"},"create_perm":"x.create"}]}`,
		"bad version":           `{"id":"x","name":{"de":"x","en":"x"},"version":"1","kinds":["core"]}`,
		"text without max":      `{"id":"x","name":{"de":"x","en":"x"},"version":"1.0.0","kinds":["list_type"],"permissions":[{"key":"x.create","label":{"de":"a","en":"a"}}],"list_types":[{"id":"t","label":{"de":"a","en":"a"},"create_perm":"x.create","settings":[{"key":"v","type":"text","default":"","label":{"de":"a","en":"a"}}]}]}`,
		"choice default":        `{"id":"x","name":{"de":"x","en":"x"},"version":"1.0.0","kinds":["list_type"],"permissions":[{"key":"x.create","label":{"de":"a","en":"a"}}],"list_types":[{"id":"t","label":{"de":"a","en":"a"},"create_perm":"x.create","settings":[{"key":"v","type":"choice","options":[{"value":"a","label":{"de":"a","en":"a"}},{"value":"b","label":{"de":"b","en":"b"}}],"default":"c","label":{"de":"a","en":"a"}}]}]}`,
		"options on boolean":    `{"id":"x","name":{"de":"x","en":"x"},"version":"1.0.0","kinds":["list_type"],"permissions":[{"key":"x.create","label":{"de":"a","en":"a"}}],"list_types":[{"id":"t","label":{"de":"a","en":"a"},"create_perm":"x.create","settings":[{"key":"v","type":"boolean","options":[{"value":"a","label":{"de":"a","en":"a"}},{"value":"b","label":{"de":"b","en":"b"}}],"default":true,"label":{"de":"a","en":"a"}}]}]}`,
		"setting twice":         `{"id":"x","name":{"de":"x","en":"x"},"version":"1.0.0","kinds":["list_type"],"permissions":[{"key":"x.create","label":{"de":"a","en":"a"}}],"list_types":[{"id":"t","label":{"de":"a","en":"a"},"create_perm":"x.create","settings":[{"key":"v","type":"boolean","default":true,"label":{"de":"a","en":"a"}},{"key":"v","type":"boolean","default":true,"label":{"de":"a","en":"a"}}]}]}`,
	}
	for name, raw := range bad {
		if _, err := plugin.Parse([]byte(raw)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestUndeclaredPermissionRefused(t *testing.T) {
	var p *auth.Principal
	if p.Has("signup.create") {
		t.Fatal("nil principal has a permission")
	}
	if (&auth.Principal{Kind: "user"}).Has("made.up") {
		t.Fatal("undeclared permission granted")
	}
	// rights come only from roles (default permissions are part of a role)
	if (&auth.Principal{Kind: "user"}).Has("signup.create") {
		t.Fatal("permission without a role")
	}
	if (&auth.Principal{Kind: "user"}).Has("core.list.edit") {
		t.Fatal("list permission checked globally")
	}
	if (&auth.Principal{Kind: "guest"}).Has("signup.create") {
		t.Fatal("guest has a permission")
	}
}

func TestSettings(t *testing.T) {
	def, _, _ := plugin.Type("signup")
	s, err := plugin.Settings(def, map[string]any{"per_user_max": 3.0})
	if err != nil || s["per_user_max"] != 3.0 || s["capacity"] != 0.0 {
		t.Fatalf("%v %v", s, err)
	}
	for _, in := range []map[string]any{{"per_user_max": 0.0}, {"per_user_max": 1.5}, {"per_user_max": "3"}, {"other": 1.0}} {
		if _, err := plugin.Settings(def, in); err == nil {
			t.Errorf("accepted %v", in)
		}
	}
}

func TestTextSetting(t *testing.T) {
	def, _, _ := plugin.Type("survey_complex")
	s, err := plugin.Settings(def, map[string]any{"thanks": "  Danke fürs Mitmachen!\r\nBis bald  "})
	if err != nil || s["thanks"] != "Danke fürs Mitmachen!\nBis bald" || s["one_per_page"] != false || s["auto_advance"] != true {
		t.Fatalf("%v %v", s, err)
	}
	for _, in := range []map[string]any{{"thanks": 3.0}, {"thanks": strings.Repeat("ä", 1001)}} {
		if _, err := plugin.Settings(def, in); err == nil {
			t.Errorf("accepted %v", in)
		}
	}
}
