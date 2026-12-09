package provider

// arubacloud_containerregistry — Container Registry 2.0 (api-version 2.0) on
// Network V2, provider 2.x.
//
// The network block references existing Network V2 resources, created
// beforehand: the subnet (its VPC is the VPC of the registry, read-only), a
// project security group and, optionally, a free Elastic IP. The API never
// creates or deletes them. The Elastic IP can be added or removed in place but
// not replaced by another one. The 1.x registry (vpc_uri_ref, V1 references)
// stays in the provider 1.x line.

import (
	"context"
	"fmt"

	aruba "github.com/Arubacloud/sdk-go/pkg/aruba"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

type ContainerRegistryResourceModel struct {
	V2CommonModel
	BillingPeriod types.String `tfsdk:"billing_period"`
	Network       types.Object `tfsdk:"network"`
	Storage       types.Object `tfsdk:"storage"`
	Settings      types.Object `tfsdk:"settings"`
	FQDN          types.String `tfsdk:"fqdn"`
}

type ContainerRegistryNetworkModel struct {
	SubnetUriRef        types.String `tfsdk:"subnet_uri_ref"`
	SecurityGroupUriRef types.String `tfsdk:"security_group_uri_ref"`
	PublicIpUriRef      types.String `tfsdk:"public_ip_uri_ref"`
	VpcUri              types.String `tfsdk:"vpc_uri"`
	NetworkInterfaceUri types.String `tfsdk:"network_interface_uri"`
	PrivateIP           types.String `tfsdk:"private_ip"`
}

type ContainerRegistryStorageModel struct {
	BlockStorageUriRef types.String `tfsdk:"block_storage_uri_ref"`
}

type ContainerRegistrySettingsModel struct {
	AdminUser             types.String `tfsdk:"admin_user"`
	ConcurrentUsersFlavor types.String `tfsdk:"concurrent_users_flavor"`
}

func registryNetworkAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"subnet_uri_ref":         types.StringType,
		"security_group_uri_ref": types.StringType,
		"public_ip_uri_ref":      types.StringType,
		"vpc_uri":                types.StringType,
		"network_interface_uri":  types.StringType,
		"private_ip":             types.StringType,
	}
}

func registryStorageAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{"block_storage_uri_ref": types.StringType}
}

func registrySettingsAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{"admin_user": types.StringType, "concurrent_users_flavor": types.StringType}
}

// eipNotReplaced rejects at plan time an Elastic IP replaced by another one:
// the API accepts only adding or removing it.
type eipNotReplaced struct{}

func (eipNotReplaced) Description(context.Context) string {
	return "The Elastic IP can be added or removed, not replaced by another one."
}

func (m eipNotReplaced) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (eipNotReplaced) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || req.StateValue.IsUnknown() || req.PlanValue.IsNull() || req.PlanValue.IsUnknown() {
		return
	}
	if old, nw := req.StateValue.ValueString(), req.PlanValue.ValueString(); old != "" && nw != "" && old != nw {
		resp.Diagnostics.AddAttributeError(req.Path, "Elastic IP cannot be replaced",
			"The registry accepts adding or removing the Elastic IP, not replacing it with another one. "+
				"Remove public_ip_uri_ref and apply, then set the new Elastic IP.")
	}
}

var containerRegistrySpec = &v2Spec[*aruba.ContainerRegistryV2, ContainerRegistryResourceModel]{
	typeName: "containerregistry",
	kind:     "ContainerRegistry",
	banner:   "**Container Registry 2.0 (api-version 2.0) on Network V2, experimental.** ",
	description: "Manages a Container Registry, a private OCI-compatible image registry. The `network` block references " +
		"existing Network V2 resources: the API does not create or delete them.",
	importAttrs: []string{"project_id", "id"},
	attrs: map[string]schema.Attribute{
		"billing_period": schema.StringAttribute{
			MarkdownDescription: "Billing cycle: `Hour`, `Month` or `Year`.",
			Optional:            true,
			Computed:            true,
			Validators:          oneOf("Hour", "Month", "Year"),
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"fqdn": kaasComputedKeep("FQDN of the registry endpoint, available once the registry is active."),
		"network": schema.SingleNestedAttribute{
			MarkdownDescription: "Network of the registry: existing Network V2 resources of the same project.",
			Required:            true,
			Attributes: map[string]schema.Attribute{
				"subnet_uri_ref": kaasRefAttr("URI of the Network V2 subnet of the registry (e.g. `arubacloud_subnet.registry.uri`). " +
					"The VPC of the registry is the VPC of this subnet."),
				"security_group_uri_ref": kaasRefAttr("URI of the Network V2 security group of the registry " +
					"(e.g. `arubacloud_securitygroup.registry.uri`)."),
				"public_ip_uri_ref": schema.StringAttribute{
					MarkdownDescription: "URI of a free Network V2 Elastic IP that exposes the registry (e.g. `arubacloud_elasticip.registry.uri`). " +
						"Optional: it can be added or removed in place, not replaced by another one. On removal the Elastic IP is released, not deleted.",
					Optional:      true,
					PlanModifiers: []planmodifier.String{eipNotReplaced{}},
				},
				"vpc_uri":               kaasComputedKeep("URI of the VPC, derived from `subnet_uri_ref`."),
				"network_interface_uri": kaasComputedKeep("URI of the network interface of the registry on its subnet, when reported by the API."),
				"private_ip":            kaasComputedKeep("Private address of the registry on its subnet."),
			},
		},
		"storage": schema.SingleNestedAttribute{
			MarkdownDescription: "Block storage volume that backs the registry image store.",
			Required:            true,
			Attributes: map[string]schema.Attribute{
				"block_storage_uri_ref": kaasRefAttr("URI of the block storage volume (e.g. `arubacloud_blockstorage.registry.uri`)."),
			},
		},
		"settings": schema.SingleNestedAttribute{
			MarkdownDescription: "Registry settings.",
			Required:            true,
			Attributes: map[string]schema.Attribute{
				"admin_user": schema.StringAttribute{
					MarkdownDescription: "Administrator username. Changing this value forces a new resource.",
					Required:            true,
					PlanModifiers:       rrString,
				},
				"concurrent_users_flavor": schema.StringAttribute{
					MarkdownDescription: "Concurrency tier (`size`): `Small`, `Medium` or `HighPerf`.",
					Optional:            true,
					Computed:            true,
					PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				},
			},
		},
	},
	path: func(m *ContainerRegistryResourceModel) string {
		return fmt.Sprintf("/projects/%s/providers/Aruba.Container/registries/%s", m.ProjectID.ValueString(), m.Id.ValueString())
	},
	build: func(ctx context.Context, m *ContainerRegistryResourceModel, d *diag.Diagnostics) *aruba.ContainerRegistryV2 {
		var nw ContainerRegistryNetworkModel
		var st ContainerRegistryStorageModel
		var se ContainerRegistrySettingsModel
		d.Append(m.Network.As(ctx, &nw, basetypes.ObjectAsOptions{})...)
		d.Append(m.Storage.As(ctx, &st, basetypes.ObjectAsOptions{})...)
		d.Append(m.Settings.As(ctx, &se, basetypes.ObjectAsOptions{})...)
		r := aruba.NewContainerRegistryV2().InProject(aruba.URI("/projects/" + m.ProjectID.ValueString())).
			WithSubnet(aruba.URI(nw.SubnetUriRef.ValueString())).
			WithSecurityGroup(aruba.URI(nw.SecurityGroupUriRef.ValueString())).
			WithBlockStorage(aruba.URI(st.BlockStorageUriRef.ValueString())).
			WithAdminUsername(se.AdminUser.ValueString())
		v2Meta(ctx, &m.V2CommonModel, d, func(n string) { r.Named(n) }, func(t ...string) { r.Tagged(t...) }, func(rg aruba.Region) { r.InRegion(rg) })
		registryMutable(r, m, nw, se)
		return r
	},
	patch: func(ctx context.Context, r *aruba.ContainerRegistryV2, m *ContainerRegistryResourceModel, d *diag.Diagnostics) {
		var nw ContainerRegistryNetworkModel
		var se ContainerRegistrySettingsModel
		d.Append(m.Network.As(ctx, &nw, basetypes.ObjectAsOptions{})...)
		d.Append(m.Settings.As(ctx, &se, basetypes.ObjectAsOptions{})...)
		r.Named(m.Name.ValueString()).RetaggedAs(ListToTags(ctx, m.Tags, d)...)
		registryMutable(r, m, nw, se)
	},
	toM: func(r *aruba.ContainerRegistryV2, m *ContainerRegistryResourceModel) {
		if bp := billingPeriodFromAPI(string(r.BillingPeriod())); bp != "" {
			m.BillingPeriod = types.StringValue(bp)
		} else if m.BillingPeriod.IsUnknown() {
			m.BillingPeriod = types.StringNull()
		}
		m.FQDN = strOrNull(r.FQDN())
		m.Network = types.ObjectValueMust(registryNetworkAttrTypes(), map[string]attr.Value{
			"subnet_uri_ref":         strOrNull(r.SubnetURI()),
			"security_group_uri_ref": strOrNull(r.SecurityGroupURI()),
			"public_ip_uri_ref":      strOrNull(r.ElasticIPURI()),
			"vpc_uri":                strOrNull(r.VPCURI()),
			"network_interface_uri":  strOrNull(r.NetworkInterfaceURI()),
			"private_ip":             strOrNull(r.PrivateIP()),
		})
		m.Storage = types.ObjectValueMust(registryStorageAttrTypes(), map[string]attr.Value{
			"block_storage_uri_ref": strOrNull(r.BlockStorageURI()),
		})
		m.Settings = types.ObjectValueMust(registrySettingsAttrTypes(), map[string]attr.Value{
			"admin_user":              strOrNull(r.AdminUsername()),
			"concurrent_users_flavor": strOrNull(r.Size()),
		})
	},
	create: func(ctx context.Context, c aruba.Client, r *aruba.ContainerRegistryV2) (*aruba.ContainerRegistryV2, error) {
		return c.FromContainerV2().Registry().Create(ctx, r)
	},
	get: func(ctx context.Context, c aruba.Client, ref aruba.Ref) (*aruba.ContainerRegistryV2, error) {
		return c.FromContainerV2().Registry().Get(ctx, ref)
	},
	update: func(ctx context.Context, c aruba.Client, r *aruba.ContainerRegistryV2) (*aruba.ContainerRegistryV2, error) {
		return c.FromContainerV2().Registry().Update(ctx, r)
	},
	del: func(ctx context.Context, c aruba.Client, ref aruba.Ref) error {
		return c.FromContainerV2().Registry().Delete(ctx, ref)
	},
}

// registryMutable applies the fields Update can change: Elastic IP, size and
// billing period.
func registryMutable(r *aruba.ContainerRegistryV2, m *ContainerRegistryResourceModel, nw ContainerRegistryNetworkModel, se ContainerRegistrySettingsModel) {
	if v := nw.PublicIpUriRef; !v.IsNull() && !v.IsUnknown() && v.ValueString() != "" {
		r.WithElasticIP(aruba.URI(v.ValueString()))
	} else {
		r.WithoutElasticIP()
	}
	if v := se.ConcurrentUsersFlavor; !v.IsNull() && !v.IsUnknown() && v.ValueString() != "" {
		r.OfSize(v.ValueString())
	}
	if !m.BillingPeriod.IsNull() && !m.BillingPeriod.IsUnknown() {
		r.BilledBy(aruba.BillingPeriod(m.BillingPeriod.ValueString()))
	}
}

// NewContainerRegistryResource returns the arubacloud_containerregistry
// resource (Container Registry 2.0).
func NewContainerRegistryResource() resource.Resource {
	return newV2Resource[*aruba.ContainerRegistryV2, ContainerRegistryResourceModel](containerRegistrySpec)()
}
