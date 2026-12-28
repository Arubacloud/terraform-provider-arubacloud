package provider

import (
	"context"

	aruba "github.com/Arubacloud/sdk-go/pkg/aruba"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func billingAttr(desc string) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: desc + " Changing this value forces a new resource.",
		Optional:            true,
		Computed:            true,
		Default:             stringdefault.StaticString("Hour"),
		PlanModifiers:       rrString,
	}
}

func reqString(desc string) schema.StringAttribute {
	return schema.StringAttribute{MarkdownDescription: desc + " Changing this value forces a new resource.", Required: true, PlanModifiers: rrString}
}

func optString(desc string) schema.StringAttribute {
	return schema.StringAttribute{MarkdownDescription: desc + " Changing this value forces a new resource.", Optional: true, Computed: true, PlanModifiers: rrKeep}
}

func computedString(desc string) schema.StringAttribute {
	return schema.StringAttribute{MarkdownDescription: "Computed. " + desc, Computed: true}
}

func oneOf(vals ...string) []validator.String {
	return []validator.String{stringvalidator.OneOf(vals...)}
}

// ---------------------------------------------------------------------------
// arubacloud_vpc_v2
// ---------------------------------------------------------------------------

type VPCV2Model struct {
	V2CommonModel
	CIDR             types.String `tfsdk:"cidr"`
	SubnetPrefixMin  types.Int64  `tfsdk:"subnet_prefix_min"`
	SubnetPrefixMax  types.Int64  `tfsdk:"subnet_prefix_max"`
	SubnetPrefixDflt types.Int64  `tfsdk:"subnet_prefix_default"`
	BillingPeriod    types.String `tfsdk:"billing_period"`
	RouterURI        types.String `tfsdk:"router_uri"`
}

func prefixAttr(desc string) schema.Int64Attribute {
	return schema.Int64Attribute{
		MarkdownDescription: desc + " Changing this value forces a new resource.",
		Optional:            true,
		Computed:            true,
		PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace(), int64planmodifier.UseStateForUnknown()},
	}
}

var vpcV2Spec = &v2Spec[*aruba.VPCV2, VPCV2Model]{
	typeName:      "vpc",
	kind:          "VPC (V2)",
	description:   "Manages a Network V2 VPC: the private IPv4 address space of the project. Only tags are modifiable.",
	nameImmutable: true,
	importAttrs:   []string{"project_id", "id"},
	attrs: map[string]schema.Attribute{
		"cidr":                  reqString("IPv4 address space (RFC 1918), e.g. `10.20.0.0/16`."),
		"subnet_prefix_min":     prefixAttr("Minimum prefix length of the subnets."),
		"subnet_prefix_max":     prefixAttr("Maximum prefix length of the subnets."),
		"subnet_prefix_default": prefixAttr("Default prefix length of the subnets."),
		"billing_period":        billingAttr("Billing period (`Hour`); the VPC is ordered at zero price."),
		"router_uri":            computedString("URI of the router of the VPC, null when it has none."),
	},
	path: func(m *VPCV2Model) string { return v2URI(m.ProjectID.ValueString(), "vpcs", m.Id.ValueString()) },
	build: func(ctx context.Context, m *VPCV2Model, d *diag.Diagnostics) *aruba.VPCV2 {
		v := aruba.NewVPCV2().InProject(aruba.URI("/projects/" + m.ProjectID.ValueString())).WithCIDR(m.CIDR.ValueString()).
			BilledBy(aruba.BillingPeriod(m.BillingPeriod.ValueString()))
		v2Meta(ctx, &m.V2CommonModel, d, func(s string) { v.Named(s) }, func(t ...string) { v.Tagged(t...) }, func(r aruba.Region) { v.InRegion(r) })
		if !m.SubnetPrefixMin.IsUnknown() && !m.SubnetPrefixMin.IsNull() {
			v.WithSubnetPrefixLength(int(m.SubnetPrefixMin.ValueInt64()), int(m.SubnetPrefixMax.ValueInt64()), int(m.SubnetPrefixDflt.ValueInt64()))
		}
		return v
	},
	patch: func(ctx context.Context, v *aruba.VPCV2, m *VPCV2Model, d *diag.Diagnostics) {
		v.RetaggedAs(ListToTags(ctx, m.Tags, d)...)
	},
	toM: func(v *aruba.VPCV2, m *VPCV2Model) {
		m.CIDR = types.StringValue(v.CIDR())
		mi, ma, de := v.SubnetPrefixLength()
		m.SubnetPrefixMin, m.SubnetPrefixMax, m.SubnetPrefixDflt = int64OrNull(mi), int64OrNull(ma), int64OrNull(de)
		if bp := v.BillingPeriod(); bp != "" {
			m.BillingPeriod = types.StringValue(string(bp))
		}
		m.RouterURI = strOrNull(v.RouterURI())
	},
	create: func(ctx context.Context, c aruba.Client, w *aruba.VPCV2) (*aruba.VPCV2, error) {
		return c.FromNetworkV2().VPCs().Create(ctx, w)
	},
	get: func(ctx context.Context, c aruba.Client, r aruba.Ref) (*aruba.VPCV2, error) {
		return c.FromNetworkV2().VPCs().Get(ctx, r)
	},
	update: func(ctx context.Context, c aruba.Client, w *aruba.VPCV2) (*aruba.VPCV2, error) {
		return c.FromNetworkV2().VPCs().Update(ctx, w)
	},
	del: func(ctx context.Context, c aruba.Client, r aruba.Ref) error {
		return c.FromNetworkV2().VPCs().Delete(ctx, r)
	},
}

func int64OrNull(v int) types.Int64 {
	if v == 0 {
		return types.Int64Null()
	}
	return types.Int64Value(int64(v))
}

// ---------------------------------------------------------------------------
// arubacloud_router_v2
// ---------------------------------------------------------------------------

type RouterV2Model struct {
	V2CommonModel
	VPCID              types.String `tfsdk:"vpc_id"`
	Edition            types.String `tfsdk:"edition"`
	SubnetURIs         types.List   `tfsdk:"subnet_uris"`
	InternetGatewayURI types.String `tfsdk:"internet_gateway_uri"`
}

var routerV2Spec = &v2Spec[*aruba.RouterV2, RouterV2Model]{
	typeName:      "router",
	kind:          "Router (V2)",
	description:   "Manages the router of a Network V2 VPC (at most one per VPC).",
	nameImmutable: true,
	importAttrs:   []string{"project_id", "vpc_id", "id"},
	attrs: map[string]schema.Attribute{
		"vpc_id": reqString("ID of the V2 VPC."),
		"edition": schema.StringAttribute{
			MarkdownDescription: "Router edition. Only `Basic` is accepted in the first release. Changing this value forces a new resource.",
			Optional:            true, Computed: true, Default: stringdefault.StaticString("Basic"),
			PlanModifiers: rrString, Validators: oneOf("Basic", "Advanced"),
		},
		"subnet_uris":          schema.ListAttribute{ElementType: types.StringType, Computed: true, MarkdownDescription: "Computed. URIs of the connected subnets."},
		"internet_gateway_uri": computedString("URI of the Internet Gateway, null when none."),
	},
	path: func(m *RouterV2Model) string {
		return v2URI(m.ProjectID.ValueString(), "vpcs", m.VPCID.ValueString(), "routers", m.Id.ValueString())
	},
	build: func(ctx context.Context, m *RouterV2Model, d *diag.Diagnostics) *aruba.RouterV2 {
		r := aruba.NewRouterV2().OfEdition(aruba.RouterEdition(m.Edition.ValueString())).
			InVPC(aruba.URI(v2URI(m.ProjectID.ValueString(), "vpcs", m.VPCID.ValueString())))
		v2Meta(ctx, &m.V2CommonModel, d, func(s string) { r.Named(s) }, func(t ...string) { r.Tagged(t...) }, func(g aruba.Region) { r.InRegion(g) })
		return r
	},
	patch: func(ctx context.Context, r *aruba.RouterV2, m *RouterV2Model, d *diag.Diagnostics) {
		r.Named(m.Name.ValueString()).RetaggedAs(ListToTags(ctx, m.Tags, d)...)
	},
	toM: func(r *aruba.RouterV2, m *RouterV2Model) {
		m.Edition = types.StringValue(string(r.Edition()))
		m.SubnetURIs = TagsToList(r.SubnetURIs())
		m.InternetGatewayURI = strOrNull(r.InternetGatewayURI())
		if id := r.VPCID(); id != "" {
			m.VPCID = types.StringValue(id)
		}
	},
	create: func(ctx context.Context, c aruba.Client, w *aruba.RouterV2) (*aruba.RouterV2, error) {
		return c.FromNetworkV2().Routers().Create(ctx, w)
	},
	get: func(ctx context.Context, c aruba.Client, r aruba.Ref) (*aruba.RouterV2, error) {
		return c.FromNetworkV2().Routers().Get(ctx, r)
	},
	update: func(ctx context.Context, c aruba.Client, w *aruba.RouterV2) (*aruba.RouterV2, error) {
		return c.FromNetworkV2().Routers().Update(ctx, w)
	},
	del: func(ctx context.Context, c aruba.Client, r aruba.Ref) error {
		return c.FromNetworkV2().Routers().Delete(ctx, r)
	},
}

// ---------------------------------------------------------------------------
// arubacloud_subnet_v2
// ---------------------------------------------------------------------------

type SubnetV2Model struct {
	V2CommonModel
	VPCID             types.String `tfsdk:"vpc_id"`
	CIDR              types.String `tfsdk:"cidr"`
	GatewayMode       types.String `tfsdk:"gateway_mode"`
	GatewayIP         types.String `tfsdk:"gateway_ip"`
	RouterURI         types.String `tfsdk:"router_uri"`
	DHCPRanges        types.List   `tfsdk:"dhcp_ranges"`
	DNSServers        types.List   `tfsdk:"dns_servers"`
	HostRoutes        types.List   `tfsdk:"host_routes"`
	RouterInterfaceIP types.String `tfsdk:"router_interface_ip"`
}

var (
	rangeObjType = types.ObjectType{AttrTypes: map[string]attr.Type{"start": types.StringType, "end": types.StringType}}
	routeObjType = types.ObjectType{AttrTypes: map[string]attr.Type{"destination": types.StringType, "next_hop": types.StringType}}
)

func pairList(ctx context.Context, l types.List, k1, k2 string, d *diag.Diagnostics) [][2]string {
	if l.IsNull() || l.IsUnknown() {
		return nil
	}
	var objs []types.Object
	d.Append(l.ElementsAs(ctx, &objs, false)...)
	out := make([][2]string, 0, len(objs))
	for _, o := range objs {
		a := o.Attributes()
		v1, ok1 := a[k1].(types.String)
		v2, ok2 := a[k2].(types.String)
		if !ok1 || !ok2 {
			d.AddError("Invalid list element", "expected string attributes "+k1+" and "+k2)
			continue
		}
		out = append(out, [2]string{v1.ValueString(), v2.ValueString()})
	}
	return out
}

func pairsToList(pairs [][2]string, t types.ObjectType, k1, k2 string, prior types.List) types.List {
	if len(pairs) == 0 && prior.IsNull() {
		return types.ListNull(t)
	}
	vals := make([]attr.Value, 0, len(pairs))
	for _, p := range pairs {
		vals = append(vals, types.ObjectValueMust(t.AttrTypes, map[string]attr.Value{k1: types.StringValue(p[0]), k2: types.StringValue(p[1])}))
	}
	return types.ListValueMust(t, vals)
}

var subnetV2Spec = &v2Spec[*aruba.SubnetV2, SubnetV2Model]{
	typeName:      "subnet",
	kind:          "Subnet (V2)",
	description:   "Manages a Network V2 subnet. It is routed when `router_uri` references the router of the same VPC.",
	nameImmutable: true,
	importAttrs:   []string{"project_id", "vpc_id", "id"},
	attrs: map[string]schema.Attribute{
		"vpc_id": reqString("ID of the V2 VPC."),
		"cidr":   reqString("Subnet block inside the VPC address space."),
		"gateway_mode": schema.StringAttribute{
			MarkdownDescription: "`Auto`, `Explicit` (requires `gateway_ip`) or `None` (isolated, cannot be routed). Changing this value forces a new resource.",
			Optional:            true, Computed: true, PlanModifiers: rrKeep, Validators: oneOf("Auto", "Explicit", "None"),
		},
		"gateway_ip": optString("Gateway IP (sets `gateway_mode` to `Explicit`)."),
		"router_uri": schema.StringAttribute{
			MarkdownDescription: "URI of the router of the same VPC; omit for an isolated subnet. Modifiable (connect/disconnect).",
			Optional:            true,
		},
		"dhcp_ranges": schema.ListAttribute{
			ElementType: rangeObjType, Optional: true,
			MarkdownDescription: "DHCP allocation ranges (`start`, `end`). Changing this value forces a new resource.",
			PlanModifiers:       []planmodifier.List{listplanmodifier.RequiresReplace()},
		},
		"dns_servers": schema.ListAttribute{ElementType: types.StringType, Optional: true, MarkdownDescription: "DNS servers announced by DHCP."},
		"host_routes": schema.ListAttribute{
			ElementType: routeObjType, Optional: true,
			MarkdownDescription: "Host routes announced by DHCP (`destination`, `next_hop`).",
		},
		"router_interface_ip": computedString("IP of the router interface on the subnet when connected."),
	},
	path: func(m *SubnetV2Model) string {
		return v2URI(m.ProjectID.ValueString(), "vpcs", m.VPCID.ValueString(), "subnets", m.Id.ValueString())
	},
	build: func(ctx context.Context, m *SubnetV2Model, d *diag.Diagnostics) *aruba.SubnetV2 {
		s := aruba.NewSubnetV2().InVPC(aruba.URI(v2URI(m.ProjectID.ValueString(), "vpcs", m.VPCID.ValueString()))).
			WithCIDR(m.CIDR.ValueString())
		v2Meta(ctx, &m.V2CommonModel, d, func(n string) { s.Named(n) }, func(t ...string) { s.Tagged(t...) }, func(r aruba.Region) { s.InRegion(r) })
		gwIP := ""
		if !m.GatewayIP.IsNull() && !m.GatewayIP.IsUnknown() {
			gwIP = m.GatewayIP.ValueString()
		}
		switch mode := m.GatewayMode.ValueString(); {
		case gwIP != "":
			s.WithGatewayIP(gwIP)
		case mode == "None":
			s.WithoutGateway()
		default:
			s.WithAutoGateway()
		}
		for _, p := range pairList(ctx, m.DHCPRanges, "start", "end", d) {
			s.WithDHCPRange(p[0], p[1])
		}
		subnetV2Mutable(ctx, s, m, d)
		return s
	},
	patch: func(ctx context.Context, s *aruba.SubnetV2, m *SubnetV2Model, d *diag.Diagnostics) {
		s.Named(m.Name.ValueString()).RetaggedAs(ListToTags(ctx, m.Tags, d)...).ReplaceDNSServers().WithoutHostRoutes().NotRouted()
		subnetV2Mutable(ctx, s, m, d)
	},
	toM: func(s *aruba.SubnetV2, m *SubnetV2Model) {
		m.CIDR = types.StringValue(s.CIDR())
		m.GatewayMode = strOrNull(string(s.GatewayMode()))
		m.GatewayIP = strOrNull(s.GatewayIP())
		m.RouterURI = strOrNull(s.RouterURI())
		m.DHCPRanges = pairsToList(s.DHCPRanges(), rangeObjType, "start", "end", m.DHCPRanges)
		m.DNSServers = listOrNull(s.DNSServers(), m.DNSServers)
		m.HostRoutes = pairsToList(s.HostRoutes(), routeObjType, "destination", "next_hop", m.HostRoutes)
		m.RouterInterfaceIP = strOrNull(s.RouterInterfaceIP())
		if id := s.VPCID(); id != "" {
			m.VPCID = types.StringValue(id)
		}
	},
	create: func(ctx context.Context, c aruba.Client, w *aruba.SubnetV2) (*aruba.SubnetV2, error) {
		return c.FromNetworkV2().Subnets().Create(ctx, w)
	},
	get: func(ctx context.Context, c aruba.Client, r aruba.Ref) (*aruba.SubnetV2, error) {
		return c.FromNetworkV2().Subnets().Get(ctx, r)
	},
	update: func(ctx context.Context, c aruba.Client, w *aruba.SubnetV2) (*aruba.SubnetV2, error) {
		return c.FromNetworkV2().Subnets().Update(ctx, w)
	},
	del: func(ctx context.Context, c aruba.Client, r aruba.Ref) error {
		return c.FromNetworkV2().Subnets().Delete(ctx, r)
	},
}

// subnetV2Mutable applies the modifiable fields (router, DNS, host routes).
func subnetV2Mutable(ctx context.Context, s *aruba.SubnetV2, m *SubnetV2Model, d *diag.Diagnostics) {
	if !m.RouterURI.IsNull() && !m.RouterURI.IsUnknown() && m.RouterURI.ValueString() != "" {
		s.RoutedBy(aruba.URI(m.RouterURI.ValueString()))
	}
	if dns := ListToTags(ctx, m.DNSServers, d); len(dns) > 0 {
		s.WithDNSServers(dns...)
	}
	for _, p := range pairList(ctx, m.HostRoutes, "destination", "next_hop", d) {
		s.WithHostRoute(p[0], p[1])
	}
}

// ---------------------------------------------------------------------------
// arubacloud_internet_gateway_v2
// ---------------------------------------------------------------------------

type InternetGatewayV2Model struct {
	V2CommonModel
	VPCID               types.String `tfsdk:"vpc_id"`
	RouterID            types.String `tfsdk:"router_id"`
	ExternalNetworkKind types.String `tfsdk:"external_network_kind"`
	ExternalNetworkURI  types.String `tfsdk:"external_network_uri"`
	ExternalNetworkIP   types.String `tfsdk:"external_network_ip"`
	BillingPeriod       types.String `tfsdk:"billing_period"`
}

var internetGatewayV2Spec = &v2Spec[*aruba.InternetGatewayV2, InternetGatewayV2Model]{
	typeName:      "internetgateway",
	kind:          "Internet Gateway (V2)",
	description:   "Manages the Internet Gateway of a Network V2 router (at most one per router, paid hourly). The external network is immutable.",
	nameImmutable: true,
	importAttrs:   []string{"project_id", "vpc_id", "router_id", "id"},
	attrs: map[string]schema.Attribute{
		"vpc_id":    reqString("ID of the V2 VPC."),
		"router_id": reqString("ID of the V2 router."),
		"external_network_kind": schema.StringAttribute{
			MarkdownDescription: "`Platform` (default) or `Dedicated` (not in the first release). Changing this value forces a new resource.",
			Optional:            true, Computed: true, Default: stringdefault.StaticString("Platform"),
			PlanModifiers: rrString, Validators: oneOf("Platform", "Dedicated"),
		},
		"external_network_uri": optString("URI of the Dedicated Network (only with `Dedicated`)."),
		"external_network_ip":  optString("Gateway IP on the Dedicated Network (only with `Dedicated`)."),
		"billing_period":       billingAttr("Billing period (`Hour`)."),
	},
	path: func(m *InternetGatewayV2Model) string {
		return v2URI(m.ProjectID.ValueString(), "vpcs", m.VPCID.ValueString(), "routers", m.RouterID.ValueString(), "internetGateways", m.Id.ValueString())
	},
	build: func(ctx context.Context, m *InternetGatewayV2Model, d *diag.Diagnostics) *aruba.InternetGatewayV2 {
		g := aruba.NewInternetGatewayV2().
			InRouter(aruba.URI(v2URI(m.ProjectID.ValueString(), "vpcs", m.VPCID.ValueString(), "routers", m.RouterID.ValueString()))).
			BilledBy(aruba.BillingPeriod(m.BillingPeriod.ValueString()))
		v2Meta(ctx, &m.V2CommonModel, d, func(n string) { g.Named(n) }, func(t ...string) { g.Tagged(t...) }, func(r aruba.Region) { g.InRegion(r) })
		if m.ExternalNetworkKind.ValueString() == "Dedicated" {
			ip := ""
			if !m.ExternalNetworkIP.IsUnknown() && !m.ExternalNetworkIP.IsNull() {
				ip = m.ExternalNetworkIP.ValueString()
			}
			g.OnDedicatedNetwork(aruba.URI(m.ExternalNetworkURI.ValueString()), ip)
		} else {
			g.OnPlatformNetwork()
		}
		return g
	},
	patch: func(ctx context.Context, g *aruba.InternetGatewayV2, m *InternetGatewayV2Model, d *diag.Diagnostics) {
		g.Named(m.Name.ValueString()).RetaggedAs(ListToTags(ctx, m.Tags, d)...)
	},
	toM: func(g *aruba.InternetGatewayV2, m *InternetGatewayV2Model) {
		m.ExternalNetworkKind = types.StringValue(string(g.ExternalNetworkKind()))
		m.ExternalNetworkURI = strOrNull(g.ExternalNetworkURI())
		m.ExternalNetworkIP = strOrNull(g.ExternalNetworkIP())
		if bp := g.BillingPeriod(); bp != "" {
			m.BillingPeriod = types.StringValue(string(bp))
		}
	},
	create: func(ctx context.Context, c aruba.Client, w *aruba.InternetGatewayV2) (*aruba.InternetGatewayV2, error) {
		return c.FromNetworkV2().InternetGateways().Create(ctx, w)
	},
	get: func(ctx context.Context, c aruba.Client, r aruba.Ref) (*aruba.InternetGatewayV2, error) {
		return c.FromNetworkV2().InternetGateways().Get(ctx, r)
	},
	update: func(ctx context.Context, c aruba.Client, w *aruba.InternetGatewayV2) (*aruba.InternetGatewayV2, error) {
		return c.FromNetworkV2().InternetGateways().Update(ctx, w)
	},
	del: func(ctx context.Context, c aruba.Client, r aruba.Ref) error {
		return c.FromNetworkV2().InternetGateways().Delete(ctx, r)
	},
}

// ---------------------------------------------------------------------------
// arubacloud_network_interface_v2
// ---------------------------------------------------------------------------

type NetworkInterfaceV2Model struct {
	V2CommonModel
	SubnetURI         types.String `tfsdk:"subnet_uri"`
	PrivateIP         types.String `tfsdk:"private_ip"`
	PortSecurity      types.Bool   `tfsdk:"port_security"`
	SecurityGroupURIs types.List   `tfsdk:"security_group_uris"`
}

var networkInterfaceV2Spec = &v2Spec[*aruba.NetworkInterfaceV2, NetworkInterfaceV2Model]{
	typeName:      "networkinterface",
	kind:          "Network Interface (V2)",
	description:   "Manages a Network V2 interface (virtual NIC) in a subnet. `port_security = false` requires a dedicated RBAC permission.",
	nameImmutable: true,
	importAttrs:   []string{"project_id", "id"},
	attrs: map[string]schema.Attribute{
		"subnet_uri": reqString("URI of the V2 subnet."),
		"private_ip": optString("Private IP; assigned by the server when omitted."),
		"port_security": schema.BoolAttribute{
			MarkdownDescription: "Port security (Security Groups and anti-spoofing). Default `true`.",
			Optional:            true, Computed: true,
			PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
		},
		"security_group_uris": schema.ListAttribute{ElementType: types.StringType, Optional: true, MarkdownDescription: "URIs of the V2 Security Groups."},
	},
	path: func(m *NetworkInterfaceV2Model) string {
		return v2URI(m.ProjectID.ValueString(), "networkInterfaces", m.Id.ValueString())
	},
	build: func(ctx context.Context, m *NetworkInterfaceV2Model, d *diag.Diagnostics) *aruba.NetworkInterfaceV2 {
		n := aruba.NewNetworkInterfaceV2().InProject(aruba.URI("/projects/" + m.ProjectID.ValueString())).
			OnSubnet(aruba.URI(m.SubnetURI.ValueString()))
		v2Meta(ctx, &m.V2CommonModel, d, func(s string) { n.Named(s) }, func(t ...string) { n.Tagged(t...) }, func(r aruba.Region) { n.InRegion(r) })
		if !m.PrivateIP.IsNull() && !m.PrivateIP.IsUnknown() && m.PrivateIP.ValueString() != "" {
			n.WithPrivateIP(m.PrivateIP.ValueString())
		}
		nicV2Mutable(ctx, n, m, d)
		return n
	},
	patch: func(ctx context.Context, n *aruba.NetworkInterfaceV2, m *NetworkInterfaceV2Model, d *diag.Diagnostics) {
		n.Named(m.Name.ValueString()).RetaggedAs(ListToTags(ctx, m.Tags, d)...).WithoutSecurityGroups()
		nicV2Mutable(ctx, n, m, d)
	},
	toM: func(n *aruba.NetworkInterfaceV2, m *NetworkInterfaceV2Model) {
		m.SubnetURI = types.StringValue(n.SubnetURI())
		m.PrivateIP = strOrNull(n.PrivateIP())
		m.PortSecurity = types.BoolValue(n.IsPortSecurityEnabled())
		m.SecurityGroupURIs = listOrNull(n.SecurityGroupURIs(), m.SecurityGroupURIs)
	},
	create: func(ctx context.Context, c aruba.Client, w *aruba.NetworkInterfaceV2) (*aruba.NetworkInterfaceV2, error) {
		return c.FromNetworkV2().NetworkInterfaces().Create(ctx, w)
	},
	get: func(ctx context.Context, c aruba.Client, r aruba.Ref) (*aruba.NetworkInterfaceV2, error) {
		return c.FromNetworkV2().NetworkInterfaces().Get(ctx, r)
	},
	update: func(ctx context.Context, c aruba.Client, w *aruba.NetworkInterfaceV2) (*aruba.NetworkInterfaceV2, error) {
		return c.FromNetworkV2().NetworkInterfaces().Update(ctx, w)
	},
	del: func(ctx context.Context, c aruba.Client, r aruba.Ref) error {
		return c.FromNetworkV2().NetworkInterfaces().Delete(ctx, r)
	},
}

func nicV2Mutable(ctx context.Context, n *aruba.NetworkInterfaceV2, m *NetworkInterfaceV2Model, d *diag.Diagnostics) {
	n.WithSecurityGroups(refsFromList(ctx, m.SecurityGroupURIs, d)...)
	if !m.PortSecurity.IsNull() && !m.PortSecurity.IsUnknown() {
		if m.PortSecurity.ValueBool() {
			n.WithPortSecurity()
		} else {
			n.WithoutPortSecurity()
		}
	}
}

// ---------------------------------------------------------------------------
// arubacloud_security_group_v2 / arubacloud_security_rule_v2
// ---------------------------------------------------------------------------

type SecurityGroupV2Model struct {
	V2CommonModel
	Stateful types.Bool `tfsdk:"stateful"`
}

var securityGroupV2Spec = &v2Spec[*aruba.SecurityGroupV2, SecurityGroupV2Model]{
	typeName:    "securitygroup",
	kind:        "Security Group (V2)",
	description: "Manages a project-level Network V2 Security Group (not tied to a VPC). Rules are `arubacloud_securityrule`.",
	importAttrs: []string{"project_id", "id"},
	attrs: map[string]schema.Attribute{
		"stateful": schema.BoolAttribute{MarkdownDescription: "Computed. Stateful flag returned by the server.", Computed: true},
	},
	path: func(m *SecurityGroupV2Model) string {
		return v2URI(m.ProjectID.ValueString(), "securityGroups", m.Id.ValueString())
	},
	build: func(ctx context.Context, m *SecurityGroupV2Model, d *diag.Diagnostics) *aruba.SecurityGroupV2 {
		g := aruba.NewSecurityGroupV2().InProject(aruba.URI("/projects/" + m.ProjectID.ValueString()))
		v2Meta(ctx, &m.V2CommonModel, d, func(s string) { g.Named(s) }, func(t ...string) { g.Tagged(t...) }, func(r aruba.Region) { g.InRegion(r) })
		return g
	},
	patch: func(ctx context.Context, g *aruba.SecurityGroupV2, m *SecurityGroupV2Model, d *diag.Diagnostics) {
		g.Named(m.Name.ValueString()).RetaggedAs(ListToTags(ctx, m.Tags, d)...)
	},
	toM: func(g *aruba.SecurityGroupV2, m *SecurityGroupV2Model) { m.Stateful = types.BoolValue(g.IsStateful()) },
	create: func(ctx context.Context, c aruba.Client, w *aruba.SecurityGroupV2) (*aruba.SecurityGroupV2, error) {
		return c.FromNetworkV2().SecurityGroups().Create(ctx, w)
	},
	get: func(ctx context.Context, c aruba.Client, r aruba.Ref) (*aruba.SecurityGroupV2, error) {
		return c.FromNetworkV2().SecurityGroups().Get(ctx, r)
	},
	update: func(ctx context.Context, c aruba.Client, w *aruba.SecurityGroupV2) (*aruba.SecurityGroupV2, error) {
		return c.FromNetworkV2().SecurityGroups().Update(ctx, w)
	},
	del: func(ctx context.Context, c aruba.Client, r aruba.Ref) error {
		return c.FromNetworkV2().SecurityGroups().Delete(ctx, r)
	},
}

type SecurityRuleV2Model struct {
	V2CommonModel
	SecurityGroupID        types.String `tfsdk:"security_group_id"`
	Direction              types.String `tfsdk:"direction"`
	IPVersion              types.String `tfsdk:"ip_version"`
	Protocol               types.String `tfsdk:"protocol"`
	PortFrom               types.Int64  `tfsdk:"port_from"`
	PortTo                 types.Int64  `tfsdk:"port_to"`
	ICMPType               types.Int64  `tfsdk:"icmp_type"`
	ICMPCode               types.Int64  `tfsdk:"icmp_code"`
	RemoteCIDR             types.String `tfsdk:"remote_cidr"`
	RemoteSecurityGroupURI types.String `tfsdk:"remote_security_group_uri"`
}

func rrInt(desc string) schema.Int64Attribute {
	return schema.Int64Attribute{
		MarkdownDescription: desc + " Changing this value forces a new resource.",
		Optional:            true,
		Computed:            true,
		PlanModifiers:       []planmodifier.Int64{int64planmodifier.RequiresReplace(), int64planmodifier.UseStateForUnknown()},
	}
}

func optInt(v types.Int64, dflt int) int {
	if v.IsNull() || v.IsUnknown() {
		return dflt
	}
	return int(v.ValueInt64())
}

var securityRuleV2Spec = &v2Spec[*aruba.SecurityRuleV2, SecurityRuleV2Model]{
	typeName:      "securityrule",
	kind:          "Security Rule (V2)",
	description:   "Manages an immutable rule of a Network V2 Security Group: every change forces a new rule.",
	nameImmutable: true,
	tagsImmutable: true,
	importAttrs:   []string{"project_id", "security_group_id", "id"},
	attrs: map[string]schema.Attribute{
		"security_group_id": reqString("ID of the V2 Security Group."),
		"direction": schema.StringAttribute{
			MarkdownDescription: "`Ingress` or `Egress`. Changing this value forces a new resource.",
			Required:            true, PlanModifiers: rrString, Validators: oneOf("Ingress", "Egress"),
		},
		"ip_version": schema.StringAttribute{
			MarkdownDescription: "`IPv4` (default) or `IPv6`. Changing this value forces a new resource.",
			Optional:            true, Computed: true, Default: stringdefault.StaticString("IPv4"),
			PlanModifiers: rrString, Validators: oneOf("IPv4", "IPv6"),
		},
		"protocol": schema.StringAttribute{
			MarkdownDescription: "`ANY`, `TCP`, `UDP` or `ICMP`. Changing this value forces a new resource.",
			Required:            true, PlanModifiers: rrString, Validators: oneOf("ANY", "TCP", "UDP", "ICMP"),
		},
		"port_from":                 rrInt("First port (TCP/UDP)."),
		"port_to":                   rrInt("Last port (TCP/UDP); defaults to `port_from`."),
		"icmp_type":                 rrInt("ICMP type."),
		"icmp_code":                 rrInt("ICMP code."),
		"remote_cidr":               optString("Remote CIDR (alternative to `remote_security_group_uri`)."),
		"remote_security_group_uri": optString("URI of the remote V2 Security Group (alternative to `remote_cidr`)."),
	},
	path: func(m *SecurityRuleV2Model) string {
		return v2URI(m.ProjectID.ValueString(), "securityGroups", m.SecurityGroupID.ValueString(), "securityRules", m.Id.ValueString())
	},
	build: func(ctx context.Context, m *SecurityRuleV2Model, d *diag.Diagnostics) *aruba.SecurityRuleV2 {
		r := aruba.NewSecurityRuleV2().
			InSecurityGroup(aruba.URI(v2URI(m.ProjectID.ValueString(), "securityGroups", m.SecurityGroupID.ValueString()))).
			WithDirection(aruba.RuleDirection(m.Direction.ValueString())).
			WithIPVersion(aruba.IPVersion(m.IPVersion.ValueString())).
			WithProtocol(aruba.RuleProtocol(m.Protocol.ValueString()))
		v2Meta(ctx, &m.V2CommonModel, d, func(s string) { r.Named(s) }, func(t ...string) { r.Tagged(t...) }, func(g aruba.Region) { r.InRegion(g) })
		if from := optInt(m.PortFrom, -1); from >= 0 {
			r.WithPorts(from, optInt(m.PortTo, from))
		}
		if t, c := optInt(m.ICMPType, -1), optInt(m.ICMPCode, -1); t >= 0 || c >= 0 {
			r.WithICMP(t, c)
		}
		if v := m.RemoteCIDR; !v.IsNull() && !v.IsUnknown() && v.ValueString() != "" {
			r.TargetingCIDR(v.ValueString())
		}
		if v := m.RemoteSecurityGroupURI; !v.IsNull() && !v.IsUnknown() && v.ValueString() != "" {
			r.TargetingSecurityGroup(aruba.URI(v.ValueString()))
		}
		if err := r.Err(); err != nil {
			d.AddError("Invalid security rule", err.Error())
		}
		return r
	},
	toM: func(r *aruba.SecurityRuleV2, m *SecurityRuleV2Model) {
		m.Direction = types.StringValue(string(r.Direction()))
		m.IPVersion = types.StringValue(string(r.IPVersion()))
		m.Protocol = types.StringValue(string(r.Protocol()))
		m.PortFrom, m.PortTo = types.Int64Null(), types.Int64Null()
		if from, to, ok := r.Ports(); ok {
			m.PortFrom, m.PortTo = types.Int64Value(int64(from)), types.Int64Value(int64(to))
		}
		m.ICMPType, m.ICMPCode = types.Int64Null(), types.Int64Null()
		if t, c, ok := r.ICMP(); ok {
			if t >= 0 {
				m.ICMPType = types.Int64Value(int64(t))
			}
			if c >= 0 {
				m.ICMPCode = types.Int64Value(int64(c))
			}
		}
		m.RemoteCIDR = strOrNull(r.RemoteCIDR())
		m.RemoteSecurityGroupURI = strOrNull(r.RemoteSecurityGroupURI())
		if id := r.SecurityGroupID(); id != "" {
			m.SecurityGroupID = types.StringValue(id)
		}
	},
	create: func(ctx context.Context, c aruba.Client, w *aruba.SecurityRuleV2) (*aruba.SecurityRuleV2, error) {
		return c.FromNetworkV2().SecurityRules().Create(ctx, w)
	},
	get: func(ctx context.Context, c aruba.Client, r aruba.Ref) (*aruba.SecurityRuleV2, error) {
		return c.FromNetworkV2().SecurityRules().Get(ctx, r)
	},
	del: func(ctx context.Context, c aruba.Client, r aruba.Ref) error {
		return c.FromNetworkV2().SecurityRules().Delete(ctx, r)
	},
}

// ---------------------------------------------------------------------------
// arubacloud_elastic_ip_v2
// ---------------------------------------------------------------------------

type ElasticIPV2Model struct {
	V2CommonModel
	InternetGatewayURI types.String `tfsdk:"internet_gateway_uri"`
	InterfaceURI       types.String `tfsdk:"interface_uri"`
	BillingPeriod      types.String `tfsdk:"billing_period"`
	Address            types.String `tfsdk:"address"`
}

var elasticIPV2Spec = &v2Spec[*aruba.ElasticIPV2, ElasticIPV2Model]{
	typeName:      "elasticip",
	kind:          "Elastic IP (V2)",
	description:   "Manages a Network V2 Elastic IP on an Internet Gateway, optionally associated with a Network Interface (paid hourly).",
	nameImmutable: true,
	importAttrs:   []string{"project_id", "id"},
	attrs: map[string]schema.Attribute{
		"internet_gateway_uri": reqString("URI of the V2 Internet Gateway."),
		"interface_uri": schema.StringAttribute{
			MarkdownDescription: "URI of the V2 Network Interface to associate; omit to leave the IP unassociated. Modifiable.",
			Optional:            true,
		},
		"billing_period": billingAttr("Billing period (`Hour`)."),
		"address":        computedString("Public IP address."),
	},
	path: func(m *ElasticIPV2Model) string {
		return v2URI(m.ProjectID.ValueString(), "elasticIps", m.Id.ValueString())
	},
	build: func(ctx context.Context, m *ElasticIPV2Model, d *diag.Diagnostics) *aruba.ElasticIPV2 {
		e := aruba.NewElasticIPV2().InProject(aruba.URI("/projects/" + m.ProjectID.ValueString())).
			ViaInternetGateway(aruba.URI(m.InternetGatewayURI.ValueString())).
			BilledBy(aruba.BillingPeriod(m.BillingPeriod.ValueString()))
		v2Meta(ctx, &m.V2CommonModel, d, func(s string) { e.Named(s) }, func(t ...string) { e.Tagged(t...) }, func(r aruba.Region) { e.InRegion(r) })
		if v := m.InterfaceURI; !v.IsNull() && !v.IsUnknown() && v.ValueString() != "" {
			e.AssociatedWith(aruba.URI(v.ValueString()))
		}
		return e
	},
	patch: func(ctx context.Context, e *aruba.ElasticIPV2, m *ElasticIPV2Model, d *diag.Diagnostics) {
		e.Named(m.Name.ValueString()).RetaggedAs(ListToTags(ctx, m.Tags, d)...)
		// The PUT leaves an omitted association unchanged: associate with the planned interface, or send
		// "association": null only when the Elastic IP read before the update is associated.
		if v := m.InterfaceURI; !v.IsNull() && !v.IsUnknown() && v.ValueString() != "" {
			e.AssociatedWith(aruba.URI(v.ValueString()))
		} else if e.AssociatedInterfaceURI() != "" {
			e.Disassociated()
		}
	},
	toM: func(e *aruba.ElasticIPV2, m *ElasticIPV2Model) {
		m.InternetGatewayURI = types.StringValue(e.InternetGatewayURI())
		m.InterfaceURI = strOrNull(e.AssociatedInterfaceURI())
		if bp := e.BillingPeriod(); bp != "" {
			m.BillingPeriod = types.StringValue(string(bp))
		}
		m.Address = strOrNull(e.Address())
	},
	create: func(ctx context.Context, c aruba.Client, w *aruba.ElasticIPV2) (*aruba.ElasticIPV2, error) {
		return c.FromNetworkV2().ElasticIPs().Create(ctx, w)
	},
	get: func(ctx context.Context, c aruba.Client, r aruba.Ref) (*aruba.ElasticIPV2, error) {
		return c.FromNetworkV2().ElasticIPs().Get(ctx, r)
	},
	update: func(ctx context.Context, c aruba.Client, w *aruba.ElasticIPV2) (*aruba.ElasticIPV2, error) {
		return c.FromNetworkV2().ElasticIPs().Update(ctx, w)
	},
	del: func(ctx context.Context, c aruba.Client, r aruba.Ref) error {
		return c.FromNetworkV2().ElasticIPs().Delete(ctx, r)
	},
}

// ---------------------------------------------------------------------------
// arubacloud_vpc_peering_v2
// ---------------------------------------------------------------------------

type VPCPeeringV2Model struct {
	V2CommonModel
	VPC1URI types.String `tfsdk:"vpc1_uri"`
	VPC2URI types.String `tfsdk:"vpc2_uri"`
}

var vpcPeeringV2Spec = &v2Spec[*aruba.VPCPeeringV2, VPCPeeringV2Model]{
	typeName:      "vpcpeering",
	kind:          "VPC Peering (V2)",
	description:   "Manages a peering between two Network V2 VPCs of the project (both need a router). Only tags are modifiable.",
	nameImmutable: true,
	importAttrs:   []string{"project_id", "id"},
	attrs: map[string]schema.Attribute{
		"vpc1_uri": reqString("URI of the first V2 VPC."),
		"vpc2_uri": reqString("URI of the second V2 VPC."),
	},
	path: func(m *VPCPeeringV2Model) string {
		return v2URI(m.ProjectID.ValueString(), "vpcPeerings", m.Id.ValueString())
	},
	build: func(ctx context.Context, m *VPCPeeringV2Model, d *diag.Diagnostics) *aruba.VPCPeeringV2 {
		p := aruba.NewVPCPeeringV2().InProject(aruba.URI("/projects/"+m.ProjectID.ValueString())).
			Between(aruba.URI(m.VPC1URI.ValueString()), aruba.URI(m.VPC2URI.ValueString()))
		v2Meta(ctx, &m.V2CommonModel, d, func(s string) { p.Named(s) }, func(t ...string) { p.Tagged(t...) }, func(r aruba.Region) { p.InRegion(r) })
		return p
	},
	patch: func(ctx context.Context, p *aruba.VPCPeeringV2, m *VPCPeeringV2Model, d *diag.Diagnostics) {
		p.RetaggedAs(ListToTags(ctx, m.Tags, d)...)
	},
	toM: func(p *aruba.VPCPeeringV2, m *VPCPeeringV2Model) {
		m.VPC1URI = types.StringValue(p.VPC1URI())
		m.VPC2URI = types.StringValue(p.VPC2URI())
	},
	create: func(ctx context.Context, c aruba.Client, w *aruba.VPCPeeringV2) (*aruba.VPCPeeringV2, error) {
		return c.FromNetworkV2().VPCPeerings().Create(ctx, w)
	},
	get: func(ctx context.Context, c aruba.Client, r aruba.Ref) (*aruba.VPCPeeringV2, error) {
		return c.FromNetworkV2().VPCPeerings().Get(ctx, r)
	},
	update: func(ctx context.Context, c aruba.Client, w *aruba.VPCPeeringV2) (*aruba.VPCPeeringV2, error) {
		return c.FromNetworkV2().VPCPeerings().Update(ctx, w)
	},
	del: func(ctx context.Context, c aruba.Client, r aruba.Ref) error {
		return c.FromNetworkV2().VPCPeerings().Delete(ctx, r)
	},
}

// NetworkV2ResourceConstructors returns the constructors of the V2 resources.
func NetworkV2ResourceConstructors() []func() resource.Resource {
	return []func() resource.Resource{
		newV2Resource[*aruba.VPCV2, VPCV2Model](vpcV2Spec),
		newV2Resource[*aruba.RouterV2, RouterV2Model](routerV2Spec),
		newV2Resource[*aruba.SubnetV2, SubnetV2Model](subnetV2Spec),
		newV2Resource[*aruba.InternetGatewayV2, InternetGatewayV2Model](internetGatewayV2Spec),
		newV2Resource[*aruba.NetworkInterfaceV2, NetworkInterfaceV2Model](networkInterfaceV2Spec),
		newV2Resource[*aruba.SecurityGroupV2, SecurityGroupV2Model](securityGroupV2Spec),
		newV2Resource[*aruba.SecurityRuleV2, SecurityRuleV2Model](securityRuleV2Spec),
		newV2Resource[*aruba.ElasticIPV2, ElasticIPV2Model](elasticIPV2Spec),
		newV2Resource[*aruba.VPCPeeringV2, VPCPeeringV2Model](vpcPeeringV2Spec),
	}
}
