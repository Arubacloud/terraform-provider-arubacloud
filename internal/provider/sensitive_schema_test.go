package provider

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rsschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

// Attributes that carry secrets must be Sensitive, so that Terraform does not
// print their values in plan and apply output.

func TestVpnTunnelResource_PSKSecretIsSensitive(t *testing.T) {
	resp := &resource.SchemaResponse{}
	NewVPNTunnelResource().Schema(context.Background(), resource.SchemaRequest{}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("schema has errors: %v", resp.Diagnostics)
	}

	attrs := resp.Schema.Attributes
	for _, name := range []string{"properties", "vpn_client_settings", "psk"} {
		nested, ok := attrs[name].(rsschema.SingleNestedAttribute)
		if !ok {
			t.Fatalf("%s: not a single nested attribute", name)
		}
		attrs = nested.Attributes
	}
	secret, ok := attrs["secret"].(rsschema.StringAttribute)
	if !ok {
		t.Fatal("properties.vpn_client_settings.psk.secret: not a string attribute")
	}
	if !secret.Sensitive {
		t.Error("properties.vpn_client_settings.psk.secret must be Sensitive")
	}
}

// In Cloud Server 2.0, user_data is write-only (the API does not return it),
// so it exists only in the resource, under settings, and not in the data source.
func TestCloudServerResource_UserDataIsSensitive(t *testing.T) {
	resp := &resource.SchemaResponse{}
	NewCloudServerResource().Schema(context.Background(), resource.SchemaRequest{}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("schema has errors: %v", resp.Diagnostics)
	}
	settings, ok := resp.Schema.Attributes["settings"].(rsschema.SingleNestedAttribute)
	if !ok {
		t.Fatal("settings: not a single nested attribute")
	}
	userData, ok := settings.Attributes["user_data"].(rsschema.StringAttribute)
	if !ok {
		t.Fatal("settings.user_data: not a string attribute")
	}
	if !userData.Sensitive {
		t.Error("settings.user_data must be Sensitive")
	}
}

func TestDataSources_SecretAttributesAreSensitive(t *testing.T) {
	cases := []struct {
		name string
		ds   func() datasource.DataSource
		attr string
	}{
		{"dbaasuser", NewDBaaSUserDataSource, "password"},
		{"kaas", NewKaaSDataSource, "kubeconfig"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := &datasource.SchemaResponse{}
			tc.ds().Schema(context.Background(), datasource.SchemaRequest{}, resp)
			if resp.Diagnostics.HasError() {
				t.Fatalf("schema has errors: %v", resp.Diagnostics)
			}
			a, ok := resp.Schema.Attributes[tc.attr].(dsschema.StringAttribute)
			if !ok {
				t.Fatalf("%s: not a string attribute", tc.attr)
			}
			if !a.Sensitive {
				t.Errorf("%s must be Sensitive", tc.attr)
			}
		})
	}
}
