package provider

// arubacloud_cloudserver — Cloud Server 2.0 (api-version 2.0) on Network V2,
// provider 2.x.
//
// The only network reference is the list of existing Network V2 network
// interfaces (arubacloud_networkinterface), possibly in different VPCs of the
// same project: subnet, VPC and security groups belong to the interface, and
// an Elastic IP is associated with the interface (arubacloud_elasticip), not
// with the server. VPC, subnet and private address are reported per interface
// (network.interfaces). The interface list and the
// flavor change in place; zone, boot volume, key pair and user data force a
// new server. The interfaces stay when the server is deleted. The 1.x Cloud
// Server (vpc_uri_ref, subnet_uri_refs, securitygroup_uri_refs,
// elastic_ip_uri_ref, V1 references) stays in the provider 1.x line.

import (
	"context"
	"fmt"

	aruba "github.com/Arubacloud/sdk-go/pkg/aruba"
	sdktypes "github.com/Arubacloud/sdk-go/pkg/types"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

type CloudServerResourceModel struct {
	V2CommonModel
	Zone          types.String `tfsdk:"zone"`
	BillingPeriod types.String `tfsdk:"billing_period"`
	Network       types.Object `tfsdk:"network"`
	Settings      types.Object `tfsdk:"settings"`
	Storage       types.Object `tfsdk:"storage"`
}

type CloudServerNetworkModel struct {
	NetworkInterfaceUriRefs types.List `tfsdk:"network_interface_uri_refs"`
	Interfaces              types.List `tfsdk:"interfaces"`
}

type CloudServerSettingsModel struct {
	FlavorName    types.String `tfsdk:"flavor_name"`
	KeyPairUriRef types.String `tfsdk:"key_pair_uri_ref"`
	UserData      types.String `tfsdk:"user_data"`
}

type CloudServerStorageModel struct {
	BootVolumeUriRef types.String `tfsdk:"boot_volume_uri_ref"`
}

func cloudServerNetworkAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"network_interface_uri_refs": types.ListType{ElemType: types.StringType},
		"interfaces":                 types.ListType{ElemType: types.ObjectType{AttrTypes: cloudServerInterfaceAttrTypes()}},
	}
}

func cloudServerInterfaceAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"uri": types.StringType, "vpc_uri": types.StringType, "subnet_uri": types.StringType,
		"private_ip": types.StringType, "mac_address": types.StringType,
	}
}

// cloudServerInterfaces flattens the interfaces reported by the server.
func cloudServerInterfaces(cs *aruba.CloudServerV2) types.List {
	ot := types.ObjectType{AttrTypes: cloudServerInterfaceAttrTypes()}
	ref := func(r *sdktypes.ReferenceResourceResponse) types.String {
		if r == nil || r.URI == nil {
			return types.StringNull()
		}
		return strOrNull(*r.URI)
	}
	deref := func(v *string) types.String {
		if v == nil {
			return types.StringNull()
		}
		return strOrNull(*v)
	}
	items := []attr.Value{}
	for _, n := range cs.NetworkInterfaces() {
		ip := deref(n.PrivateIP)
		if ip.IsNull() && len(n.IPs) > 0 {
			ip = types.StringValue(n.IPs[0])
		}
		items = append(items, types.ObjectValueMust(ot.AttrTypes, map[string]attr.Value{
			"uri": deref(n.URI), "vpc_uri": ref(n.VPC), "subnet_uri": ref(n.Subnet),
			"private_ip": ip, "mac_address": deref(n.MacAddress),
		}))
	}
	return types.ListValueMust(ot, items)
}

func cloudServerSettingsAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{"flavor_name": types.StringType, "key_pair_uri_ref": types.StringType, "user_data": types.StringType}
}

func cloudServerStorageAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{"boot_volume_uri_ref": types.StringType}
}

// interfacesKept keeps network.interfaces from the state while the list of
// interface URIs does not change: VPC, subnet and address come from them.
type interfacesKept struct{}

func (interfacesKept) Description(context.Context) string {
	return "Keeps the prior value while network_interface_uri_refs does not change."
}

func (m interfacesKept) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (interfacesKept) PlanModifyList(ctx context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse) {
	if req.StateValue.IsNull() || !req.PlanValue.IsUnknown() {
		return
	}
	refs := path.Root("network").AtName("network_interface_uri_refs")
	var planned, prior types.List
	if d := req.Plan.GetAttribute(ctx, refs, &planned); d.HasError() {
		return
	}
	if d := req.State.GetAttribute(ctx, refs, &prior); d.HasError() {
		return
	}
	if !planned.IsUnknown() && planned.Equal(prior) {
		resp.PlanValue = req.StateValue
	}
}

var cloudServerSpec = &v2Spec[*aruba.CloudServerV2, CloudServerResourceModel]{
	typeName: "cloudserver",
	kind:     "CloudServer",
	banner:   "**Cloud Server 2.0 (api-version 2.0) on Network V2, experimental.** ",
	description: "Manages a Cloud Server, a virtual machine. Its only network reference is the list of existing " +
		"Network V2 network interfaces (`arubacloud_networkinterface`): subnet, VPC and security groups belong to " +
		"the interface, and a public address comes from an Elastic IP associated with the interface " +
		"(`arubacloud_elasticip`). The API does not create or delete the interfaces. The Compute API takes one " +
		"change per update (one interface added or removed, or the flavor, or the billing period): when a plan " +
		"changes more, the provider applies them one after the other, waiting for the server in between, and " +
		"saves the state after each one.",
	importAttrs: []string{"project_id", "id"},
	attrs: map[string]schema.Attribute{
		"zone": kaasRefAttr("Data center zone (e.g. `ITBG-1`). See the " +
			"[available zones](https://api.arubacloud.com/docs/metadata/#location-and-data-center)."),
		"billing_period": schema.StringAttribute{
			MarkdownDescription: "Billing cycle: `Hour`, `Month` or `Year`.",
			Optional:            true,
			Computed:            true,
			Validators:          oneOf("Hour", "Month", "Year"),
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"network": schema.SingleNestedAttribute{
			MarkdownDescription: "Network of the server: existing Network V2 network interfaces of the same project, " +
				"possibly in different VPCs.",
			Required: true,
			Attributes: map[string]schema.Attribute{
				"network_interface_uri_refs": schema.ListAttribute{
					ElementType: types.StringType,
					MarkdownDescription: "URIs of the Network V2 network interfaces of the server (e.g. " +
						"`arubacloud_networkinterface.web.uri`), at least one, of the same project (possibly in " +
						"different VPCs), not used by another server. Can change in place: added interfaces are " +
						"connected, removed ones are disconnected and kept.",
					Required:   true,
					Validators: []validator.List{listvalidator.SizeAtLeast(1), listvalidator.UniqueValues()},
				},
				"interfaces": schema.ListNestedAttribute{
					MarkdownDescription: "Computed. Connected interfaces as reported by the server, with VPC, " +
						"subnet and private address derived from each interface.",
					Computed:      true,
					PlanModifiers: []planmodifier.List{interfacesKept{}},
					NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
						"uri":         schema.StringAttribute{MarkdownDescription: "URI of the network interface.", Computed: true},
						"vpc_uri":     schema.StringAttribute{MarkdownDescription: "URI of the VPC of the interface.", Computed: true},
						"subnet_uri":  schema.StringAttribute{MarkdownDescription: "URI of the subnet of the interface.", Computed: true},
						"private_ip":  schema.StringAttribute{MarkdownDescription: "Private address of the interface.", Computed: true},
						"mac_address": schema.StringAttribute{MarkdownDescription: "MAC address of the interface.", Computed: true},
					}},
				},
			},
		},
		"settings": schema.SingleNestedAttribute{
			MarkdownDescription: "Compute and access settings.",
			Required:            true,
			Attributes: map[string]schema.Attribute{
				"flavor_name": schema.StringAttribute{
					MarkdownDescription: "Flavor (e.g. `CSO4A8` for 4 vCPU / 8 GB RAM). See the " +
						"[available flavors](https://api.arubacloud.com/docs/metadata/#cloudserver-flavors). " +
						"Can change in place (resize).",
					Required: true,
				},
				"key_pair_uri_ref": schema.StringAttribute{
					MarkdownDescription: "URI of the SSH key pair (`arubacloud_keypair.ops.uri`). Optional. " +
						"Changing this value forces a new resource.",
					Optional:      true,
					PlanModifiers: rrString,
				},
				"user_data": schema.StringAttribute{
					MarkdownDescription: "Cloud-Init configuration passed to the server at first boot. Write-only: " +
						"the API does not return it. Changing this value forces a new resource.",
					Optional:      true,
					Sensitive:     true,
					PlanModifiers: rrString,
				},
			},
		},
		"storage": schema.SingleNestedAttribute{
			MarkdownDescription: "Storage of the server.",
			Required:            true,
			Attributes: map[string]schema.Attribute{
				"boot_volume_uri_ref": kaasRefAttr("URI of the bootable block storage (`arubacloud_blockstorage.boot.uri`)."),
			},
		},
	},
	path: func(m *CloudServerResourceModel) string {
		return fmt.Sprintf("/projects/%s/providers/Aruba.Compute/cloudServers/%s", m.ProjectID.ValueString(), m.Id.ValueString())
	},
	build: func(ctx context.Context, m *CloudServerResourceModel, d *diag.Diagnostics) *aruba.CloudServerV2 {
		var st CloudServerStorageModel
		var se CloudServerSettingsModel
		d.Append(m.Storage.As(ctx, &st, basetypes.ObjectAsOptions{})...)
		d.Append(m.Settings.As(ctx, &se, basetypes.ObjectAsOptions{})...)
		cs := aruba.NewCloudServerV2().InProject(aruba.URI("/projects/" + m.ProjectID.ValueString())).
			InZone(aruba.Zone(m.Zone.ValueString())).
			BootingFrom(aruba.URI(st.BootVolumeUriRef.ValueString()))
		if kp := se.KeyPairUriRef.ValueString(); kp != "" {
			cs.UsingKeyPair(aruba.URI(kp))
		}
		if ud := se.UserData.ValueString(); ud != "" {
			cs.WithUserData(ud)
		}
		v2Meta(ctx, &m.V2CommonModel, d, func(n string) { cs.Named(n) }, func(t ...string) { cs.Tagged(t...) }, func(r aruba.Region) { cs.InRegion(r) })
		cloudServerMutable(ctx, cs, m, se, d)
		return cs
	},
	patch: func(ctx context.Context, cs *aruba.CloudServerV2, m *CloudServerResourceModel, d *diag.Diagnostics) {
		var se CloudServerSettingsModel
		d.Append(m.Settings.As(ctx, &se, basetypes.ObjectAsOptions{})...)
		cs.Named(m.Name.ValueString()).RetaggedAs(ListToTags(ctx, m.Tags, d)...)
		if ud := se.UserData.ValueString(); ud != "" {
			cs.WithUserData(ud)
		}
		cloudServerMutable(ctx, cs, m, se, d)
	},
	toM: func(cs *aruba.CloudServerV2, m *CloudServerResourceModel) {
		if bp := billingPeriodFromAPI(string(cs.BillingPeriod())); bp != "" {
			m.BillingPeriod = types.StringValue(bp)
		} else if m.BillingPeriod.IsUnknown() {
			m.BillingPeriod = types.StringNull()
		}
		if z := cs.Zone(); z != "" {
			m.Zone = types.StringValue(string(z))
		}
		var priorNw CloudServerNetworkModel
		if !m.Network.IsNull() && !m.Network.IsUnknown() {
			_ = m.Network.As(context.Background(), &priorNw, basetypes.ObjectAsOptions{})
		}
		m.Network = types.ObjectValueMust(cloudServerNetworkAttrTypes(), map[string]attr.Value{
			"network_interface_uri_refs": listOrNull(cs.NetworkInterfaceURIs(), priorNw.NetworkInterfaceUriRefs),
			"interfaces":                 cloudServerInterfaces(cs),
		})
		var priorSe CloudServerSettingsModel
		if !m.Settings.IsNull() && !m.Settings.IsUnknown() {
			_ = m.Settings.As(context.Background(), &priorSe, basetypes.ObjectAsOptions{})
		}
		userData := priorSe.UserData // write-only: the API never returns it
		if userData.IsUnknown() {
			userData = types.StringNull()
		}
		m.Settings = types.ObjectValueMust(cloudServerSettingsAttrTypes(), map[string]attr.Value{
			"flavor_name":      strOrNull(string(cs.Flavor())),
			"key_pair_uri_ref": strOrNull(cs.KeyPairURI()),
			"user_data":        userData,
		})
		m.Storage = types.ObjectValueMust(cloudServerStorageAttrTypes(), map[string]attr.Value{
			"boot_volume_uri_ref": strOrNull(cs.BootVolumeURI()),
		})
	},
	create: func(ctx context.Context, c aruba.Client, cs *aruba.CloudServerV2) (*aruba.CloudServerV2, error) {
		return c.FromComputeV2().CloudServers().Create(ctx, cs)
	},
	get: func(ctx context.Context, c aruba.Client, r aruba.Ref) (*aruba.CloudServerV2, error) {
		return c.FromComputeV2().CloudServers().Get(ctx, r)
	},
	update: func(ctx context.Context, c aruba.Client, cs *aruba.CloudServerV2) (*aruba.CloudServerV2, error) {
		return c.FromComputeV2().CloudServers().Update(ctx, cs)
	},
	// The Compute API takes one change per update (one interface added or removed, or the
	// flavor, or the billing period): a plan with more changes is applied as a sequence of updates.
	updateInSteps: func(ctx context.Context, c aruba.Client, current, desired *aruba.CloudServerV2,
		onStep func(*aruba.CloudServerV2), opts []aruba.WaitOption) (*aruba.CloudServerV2, error) {
		return aruba.UpdateCloudServerV2InSteps(ctx, c.FromComputeV2().CloudServers(), current, desired,
			func(_, _ int, cs *aruba.CloudServerV2) { onStep(cs) }, opts...)
	},
	del: func(ctx context.Context, c aruba.Client, r aruba.Ref) error {
		return c.FromComputeV2().CloudServers().Delete(ctx, r)
	},
}

// cloudServerMutable applies the fields Update can change: flavor, billing
// period and network interfaces.
func cloudServerMutable(ctx context.Context, cs *aruba.CloudServerV2, m *CloudServerResourceModel, se CloudServerSettingsModel, d *diag.Diagnostics) {
	cs.OfFlavor(aruba.CloudServerFlavor(se.FlavorName.ValueString()))
	if !m.BillingPeriod.IsNull() && !m.BillingPeriod.IsUnknown() {
		cs.BilledBy(aruba.BillingPeriod(m.BillingPeriod.ValueString()))
	}
	var nw CloudServerNetworkModel
	d.Append(m.Network.As(ctx, &nw, basetypes.ObjectAsOptions{})...)
	cs.ReplaceNetworkInterfaces(refsFromList(ctx, nw.NetworkInterfaceUriRefs, d)...)
}

// NewCloudServerResource returns the arubacloud_cloudserver resource (Cloud Server 2.0).
func NewCloudServerResource() resource.Resource {
	return newV2Resource[*aruba.CloudServerV2, CloudServerResourceModel](cloudServerSpec)()
}
