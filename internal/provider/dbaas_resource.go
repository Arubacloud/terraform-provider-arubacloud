package provider

// arubacloud_dbaas — DBaaS 2.0 (api-version 2.0) on Network V2, provider 2.x.
//
// The network block references existing Network V2 resources, created
// beforehand: the subnet (its VPC is the VPC of the instance, read-only), a
// project security group and, optionally, free Elastic IPs that expose the
// nodes (the i-th exposes node i). The API never creates or deletes them.
// Subnet and security group are immutable; the Elastic IPs can be added,
// removed or changed in place. The 1.x DBaaS (vpc_uri_ref, a single
// elastic_ip_uri_ref, V1 references) stays in the provider 1.x line.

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

type DBaaSResourceModel struct {
	V2CommonModel
	Zone          types.String `tfsdk:"zone"`
	EngineID      types.String `tfsdk:"engine_id"`
	Flavor        types.String `tfsdk:"flavor"`
	BillingPeriod types.String `tfsdk:"billing_period"`
	Storage       types.Object `tfsdk:"storage"`
	Network       types.Object `tfsdk:"network"`
}

type DBaaSStorageModel struct {
	SizeGB      types.Int64  `tfsdk:"size_gb"`
	Autoscaling types.Object `tfsdk:"autoscaling"`
}

type DBaaSAutoscalingModel struct {
	Enabled        types.Bool  `tfsdk:"enabled"`
	AvailableSpace types.Int64 `tfsdk:"available_space"`
	StepSize       types.Int64 `tfsdk:"step_size"`
}

type DBaaSNetworkModel struct {
	SubnetUriRef        types.String `tfsdk:"subnet_uri_ref"`
	SecurityGroupUriRef types.String `tfsdk:"security_group_uri_ref"`
	ElasticIpUriRefs    types.List   `tfsdk:"elastic_ip_uri_refs"`
	VpcUri              types.String `tfsdk:"vpc_uri"`
	PrivateIP           types.String `tfsdk:"private_ip"`
}

func dbaasAutoscalingAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{"enabled": types.BoolType, "available_space": types.Int64Type, "step_size": types.Int64Type}
}

func dbaasStorageAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{"size_gb": types.Int64Type, "autoscaling": types.ObjectType{AttrTypes: dbaasAutoscalingAttrTypes()}}
}

func dbaasNetworkAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"subnet_uri_ref":         types.StringType,
		"security_group_uri_ref": types.StringType,
		"elastic_ip_uri_refs":    types.ListType{ElemType: types.StringType},
		"vpc_uri":                types.StringType,
		"private_ip":             types.StringType,
	}
}

var dbaasSpec = &v2Spec[*aruba.DBaaSV2, DBaaSResourceModel]{
	typeName: "dbaas",
	kind:     "DBaaS",
	banner:   "**DBaaS 2.0 (api-version 2.0) on Network V2, experimental.** ",
	description: "Manages a DBaaS instance, a managed database. The `network` block references existing Network V2 " +
		"resources: the API does not create or delete them.",
	importAttrs: []string{"project_id", "id"},
	attrs: map[string]schema.Attribute{
		"zone": kaasRefAttr("Data center zone (e.g. `ITBG-1`)."),
		"engine_id": kaasRefAttr("Database engine (e.g. `mysql-8.0`). See the " +
			"[available engines](https://api.arubacloud.com/docs/metadata/#dbaas-engines)."),
		"flavor": schema.StringAttribute{
			MarkdownDescription: "Flavor of the nodes (e.g. `DBO2A4`). See the [available flavors](https://api.arubacloud.com/docs/metadata/#dbaas-flavors).",
			Required:            true,
		},
		"billing_period": schema.StringAttribute{
			MarkdownDescription: "Billing cycle: `Hour`, `Month` or `Year`.",
			Optional:            true,
			Computed:            true,
			Validators:          oneOf("Hour", "Month", "Year"),
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"storage": schema.SingleNestedAttribute{
			MarkdownDescription: "Storage of the instance.",
			Required:            true,
			Attributes: map[string]schema.Attribute{
				"size_gb": schema.Int64Attribute{MarkdownDescription: "Storage size in GB.", Required: true},
				"autoscaling": schema.SingleNestedAttribute{
					MarkdownDescription: "Storage autoscaling.",
					Optional:            true,
					Attributes: map[string]schema.Attribute{
						"enabled":         schema.BoolAttribute{MarkdownDescription: "Whether autoscaling is enabled.", Required: true},
						"available_space": schema.Int64Attribute{MarkdownDescription: "Free space threshold in GB.", Required: true},
						"step_size":       schema.Int64Attribute{MarkdownDescription: "GB added on each autoscaling event.", Required: true},
					},
				},
			},
		},
		"network": schema.SingleNestedAttribute{
			MarkdownDescription: "Network of the instance: existing Network V2 resources of the same project.",
			Required:            true,
			Attributes: map[string]schema.Attribute{
				"subnet_uri_ref": kaasRefAttr("URI of the Network V2 subnet of the instance (e.g. `arubacloud_subnet.db.uri`). " +
					"The VPC of the instance is the VPC of this subnet."),
				"security_group_uri_ref": schema.StringAttribute{
					MarkdownDescription: "URI of the Network V2 security group of the nodes " +
						"(e.g. `arubacloud_securitygroup.db.uri`). Can change in place.",
					Required: true,
				},
				"elastic_ip_uri_refs": schema.ListAttribute{
					ElementType: types.StringType,
					MarkdownDescription: "URIs of free Network V2 Elastic IPs that expose the nodes: the i-th exposes node i, " +
						"at most one per node, no repetitions. Optional (no public exposure); can change in place. " +
						"A removed Elastic IP is released, not deleted.",
					Optional: true,
				},
				"vpc_uri":    kaasComputedKeep("URI of the VPC, derived from `subnet_uri_ref`."),
				"private_ip": kaasComputedKeep("Private address of the instance."),
			},
		},
	},
	path: func(m *DBaaSResourceModel) string {
		return fmt.Sprintf("/projects/%s/providers/Aruba.Database/dbaas/%s", m.ProjectID.ValueString(), m.Id.ValueString())
	},
	build: func(ctx context.Context, m *DBaaSResourceModel, d *diag.Diagnostics) *aruba.DBaaSV2 {
		var nw DBaaSNetworkModel
		d.Append(m.Network.As(ctx, &nw, basetypes.ObjectAsOptions{})...)
		db := aruba.NewDBaaSV2().InProject(aruba.URI("/projects/" + m.ProjectID.ValueString())).
			InZone(aruba.Zone(m.Zone.ValueString())).
			OfEngine(aruba.DatabaseEngine(m.EngineID.ValueString())).
			WithSubnet(aruba.URI(nw.SubnetUriRef.ValueString()))
		v2Meta(ctx, &m.V2CommonModel, d, func(n string) { db.Named(n) }, func(t ...string) { db.Tagged(t...) }, func(r aruba.Region) { db.InRegion(r) })
		dbaasMutable(ctx, db, m, nw, d)
		return db
	},
	patch: func(ctx context.Context, db *aruba.DBaaSV2, m *DBaaSResourceModel, d *diag.Diagnostics) {
		var nw DBaaSNetworkModel
		d.Append(m.Network.As(ctx, &nw, basetypes.ObjectAsOptions{})...)
		db.Named(m.Name.ValueString()).RetaggedAs(ListToTags(ctx, m.Tags, d)...)
		dbaasMutable(ctx, db, m, nw, d)
	},
	toM: func(db *aruba.DBaaSV2, m *DBaaSResourceModel) {
		if bp := billingPeriodFromAPI(string(db.BillingPeriod())); bp != "" {
			m.BillingPeriod = types.StringValue(bp)
		} else if m.BillingPeriod.IsUnknown() {
			m.BillingPeriod = types.StringNull()
		}
		if z := db.Zone(); z != "" {
			m.Zone = types.StringValue(string(z))
		}
		m.EngineID = strOrNull(string(db.Engine()))
		m.Flavor = strOrNull(string(db.Flavor()))

		var prior DBaaSStorageModel
		if !m.Storage.IsNull() && !m.Storage.IsUnknown() {
			_ = m.Storage.As(context.Background(), &prior, basetypes.ObjectAsOptions{})
		}
		auto := types.ObjectNull(dbaasAutoscalingAttrTypes())
		if on, avail, step := db.Autoscaling(); on || (!prior.Autoscaling.IsNull() && !prior.Autoscaling.IsUnknown()) {
			auto = types.ObjectValueMust(dbaasAutoscalingAttrTypes(), map[string]attr.Value{
				"enabled": types.BoolValue(on), "available_space": types.Int64Value(int64(avail)), "step_size": types.Int64Value(int64(step)),
			})
		}
		m.Storage = types.ObjectValueMust(dbaasStorageAttrTypes(), map[string]attr.Value{
			"size_gb":     types.Int64Value(int64(db.SizeGB())),
			"autoscaling": auto,
		})

		var priorNw DBaaSNetworkModel
		if !m.Network.IsNull() && !m.Network.IsUnknown() {
			_ = m.Network.As(context.Background(), &priorNw, basetypes.ObjectAsOptions{})
		}
		m.Network = types.ObjectValueMust(dbaasNetworkAttrTypes(), map[string]attr.Value{
			"subnet_uri_ref":         strOrNull(db.SubnetURI()),
			"security_group_uri_ref": strOrNull(db.SecurityGroupURI()),
			"elastic_ip_uri_refs":    listOrNull(db.ElasticIPURIs(), priorNw.ElasticIpUriRefs),
			"vpc_uri":                strOrNull(db.VPCURI()),
			"private_ip":             strOrNull(db.PrivateIP()),
		})
	},
	create: func(ctx context.Context, c aruba.Client, db *aruba.DBaaSV2) (*aruba.DBaaSV2, error) {
		return c.FromDatabaseV2().DBaaS().Create(ctx, db)
	},
	get: func(ctx context.Context, c aruba.Client, r aruba.Ref) (*aruba.DBaaSV2, error) {
		return c.FromDatabaseV2().DBaaS().Get(ctx, r)
	},
	update: func(ctx context.Context, c aruba.Client, db *aruba.DBaaSV2) (*aruba.DBaaSV2, error) {
		return c.FromDatabaseV2().DBaaS().Update(ctx, db)
	},
	del: func(ctx context.Context, c aruba.Client, r aruba.Ref) error {
		return c.FromDatabaseV2().DBaaS().Delete(ctx, r)
	},
}

// dbaasMutable applies the fields Update can change: flavor, storage,
// autoscaling, billing period and Elastic IPs.
func dbaasMutable(ctx context.Context, db *aruba.DBaaSV2, m *DBaaSResourceModel, nw DBaaSNetworkModel, d *diag.Diagnostics) {
	db.OfFlavor(aruba.DBaaSFlavor(m.Flavor.ValueString()))
	db.WithSecurityGroup(aruba.URI(nw.SecurityGroupUriRef.ValueString()))
	var st DBaaSStorageModel
	d.Append(m.Storage.As(ctx, &st, basetypes.ObjectAsOptions{})...)
	db.SizedGB(int(st.SizeGB.ValueInt64()))
	if !st.Autoscaling.IsNull() && !st.Autoscaling.IsUnknown() {
		var a DBaaSAutoscalingModel
		d.Append(st.Autoscaling.As(ctx, &a, basetypes.ObjectAsOptions{})...)
		if a.Enabled.ValueBool() {
			db.WithAutoscaling(int(a.AvailableSpace.ValueInt64()), int(a.StepSize.ValueInt64()))
		} else {
			db.WithoutAutoscaling()
		}
	}
	if !m.BillingPeriod.IsNull() && !m.BillingPeriod.IsUnknown() {
		db.BilledBy(aruba.BillingPeriod(m.BillingPeriod.ValueString()))
	}
	var eips []aruba.Ref
	for _, u := range ListToTags(ctx, nw.ElasticIpUriRefs, d) {
		eips = append(eips, aruba.URI(u))
	}
	db.ReplaceElasticIPs(eips...)
}

// NewDBaaSResource returns the arubacloud_dbaas resource (DBaaS 2.0).
func NewDBaaSResource() resource.Resource {
	return newV2Resource[*aruba.DBaaSV2, DBaaSResourceModel](dbaasSpec)()
}
