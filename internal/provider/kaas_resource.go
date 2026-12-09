package provider

// arubacloud_kaas — KaaS 2.0 (api-version 2.0) on Network V2, provider 2.x.
//
// The network block references three existing Network V2 resources, created
// beforehand (for example arubacloud_subnet and arubacloud_securitygroup): the
// load balancer subnet, the node subnet and the security group of the nodes.
// The API creates only the cluster: it never creates or deletes them. The VPC
// is derived from the load balancer subnet and is read-only. The 1.x KaaS
// (vpc_uri_ref, node_cidr {address, name}, security_group_name) stays in the
// provider 1.x line, on Network V1.

import (
	"context"
	"encoding/base64"
	"fmt"

	aruba "github.com/Arubacloud/sdk-go/pkg/aruba"
	sdktypes "github.com/Arubacloud/sdk-go/pkg/types"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

type KaaSResourceModel struct {
	V2CommonModel
	BillingPeriod types.String `tfsdk:"billing_period"`
	ManagementIP  types.String `tfsdk:"management_ip"`
	Kubeconfig    types.String `tfsdk:"kubeconfig"`
	Network       types.Object `tfsdk:"network"`
	Settings      types.Object `tfsdk:"settings"`
}

type KaaSNetworkModel struct {
	SubnetUriRef        types.String `tfsdk:"subnet_uri_ref"`
	NodeCIDRUriRef      types.String `tfsdk:"node_cidr_uri_ref"`
	SecurityGroupUriRef types.String `tfsdk:"security_group_uri_ref"`
	PodCIDR             types.String `tfsdk:"pod_cidr"`
	VpcUri              types.String `tfsdk:"vpc_uri"`
	NodeCIDRAddress     types.String `tfsdk:"node_cidr_address"`
}

type KaaSSettingsModel struct {
	KubernetesVersion types.String `tfsdk:"kubernetes_version"`
	NodePools         types.List   `tfsdk:"node_pools"`
	HA                types.Bool   `tfsdk:"ha"`
}

type KaaSNodePoolModel struct {
	Name        types.String `tfsdk:"name"`
	Nodes       types.Int64  `tfsdk:"nodes"`
	Instance    types.String `tfsdk:"instance"`
	Zone        types.String `tfsdk:"zone"`
	Autoscaling types.Bool   `tfsdk:"autoscaling"`
	MinCount    types.Int64  `tfsdk:"min_count"`
	MaxCount    types.Int64  `tfsdk:"max_count"`
}

func kaasNetworkAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"subnet_uri_ref":         types.StringType,
		"node_cidr_uri_ref":      types.StringType,
		"security_group_uri_ref": types.StringType,
		"pod_cidr":               types.StringType,
		"vpc_uri":                types.StringType,
		"node_cidr_address":      types.StringType,
	}
}

// nodePoolAttrTypes returns the attr.Type map for the node_pools list element.
func nodePoolAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"name":        types.StringType,
		"nodes":       types.Int64Type,
		"instance":    types.StringType,
		"zone":        types.StringType,
		"autoscaling": types.BoolType,
		"min_count":   types.Int64Type,
		"max_count":   types.Int64Type,
	}
}

func kaasSettingsAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"kubernetes_version": types.StringType,
		"node_pools":         types.ListType{ElemType: types.ObjectType{AttrTypes: nodePoolAttrTypes()}},
		"ha":                 types.BoolType,
	}
}

func kaasRefAttr(desc string) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: desc + " Changing this value forces a new resource.",
		Required:            true,
		PlanModifiers:       rrString,
	}
}

func kaasComputedKeep(desc string) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: "Computed. " + desc,
		Computed:            true,
		PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

var kaasSpec = &v2Spec[*aruba.KaaSV2, KaaSResourceModel]{
	typeName: "kaas",
	kind:     "KaaS",
	banner:   "**KaaS 2.0 (api-version 2.0) on Network V2, experimental.** ",
	description: "Manages a Kubernetes cluster (KaaS). The `network` block references existing Network V2 " +
		"resources: the API creates only the cluster and does not create or delete the subnets or the security group.",
	importAttrs: []string{"project_id", "id"},
	attrs: map[string]schema.Attribute{
		"billing_period": schema.StringAttribute{
			MarkdownDescription: "Billing cycle: `Hour`, `Month` or `Year`.",
			Optional:            true,
			Computed:            true,
			Validators:          oneOf("Hour", "Month", "Year"),
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"management_ip": kaasComputedKeep("Management IP of the cluster control plane, available once the cluster is active."),
		"kubeconfig": schema.StringAttribute{
			MarkdownDescription: "Computed. Kubeconfig YAML for `kubectl`, populated when the cluster is active. Sensitive.",
			Computed:            true,
			Sensitive:           true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"network": schema.SingleNestedAttribute{
			MarkdownDescription: "Network of the cluster: three existing Network V2 resources of the same project. " +
				"The names follow the 1.x API (`subnet`, `nodeCidr`, `securityGroup`).",
			Required: true,
			Attributes: map[string]schema.Attribute{
				"subnet_uri_ref": kaasRefAttr("URI of the Network V2 subnet where the load balancers of `LoadBalancer` " +
					"Services are created (e.g. `arubacloud_subnet.lb.uri`). The VPC of the cluster is the VPC of this subnet."),
				"node_cidr_uri_ref": kaasRefAttr("URI of the Network V2 subnet of the cluster nodes, in the VPC of " +
					"`subnet_uri_ref` (e.g. `arubacloud_subnet.nodes.uri`). The name follows the 1.x `nodeCidr`: the node CIDR " +
					"is the CIDR of this subnet, not a block to create."),
				"security_group_uri_ref": kaasRefAttr("URI of the Network V2 security group applied to the cluster nodes " +
					"(e.g. `arubacloud_securitygroup.k8s.uri`)."),
				"pod_cidr": schema.StringAttribute{
					MarkdownDescription: "CIDR of the pod network. Optional (server default). Changing this value forces a new resource.",
					Optional:            true,
					Computed:            true,
					PlanModifiers:       rrKeep,
				},
				"vpc_uri":           kaasComputedKeep("URI of the VPC, derived from `subnet_uri_ref`."),
				"node_cidr_address": kaasComputedKeep("CIDR of the node subnet."),
			},
		},
		"settings": schema.SingleNestedAttribute{
			MarkdownDescription: "Kubernetes version and node pools.",
			Required:            true,
			Attributes: map[string]schema.Attribute{
				"kubernetes_version": schema.StringAttribute{
					MarkdownDescription: "Kubernetes version (e.g. `1.33.2`).",
					Required:            true,
				},
				"node_pools": schema.ListNestedAttribute{
					MarkdownDescription: "Node pools of the cluster.",
					Required:            true,
					NestedObject: schema.NestedAttributeObject{
						Attributes: map[string]schema.Attribute{
							"name":        schema.StringAttribute{MarkdownDescription: "Name of the node pool.", Required: true},
							"nodes":       schema.Int64Attribute{MarkdownDescription: "Number of nodes.", Required: true},
							"instance":    schema.StringAttribute{MarkdownDescription: "Node flavour (e.g. `K2A4`).", Required: true},
							"zone":        schema.StringAttribute{MarkdownDescription: "Datacenter zone code (e.g. `ITBG-1`).", Required: true},
							"autoscaling": schema.BoolAttribute{MarkdownDescription: "Scale between `min_count` and `max_count`.", Optional: true},
							"min_count":   schema.Int64Attribute{MarkdownDescription: "Minimum nodes with autoscaling.", Optional: true},
							"max_count":   schema.Int64Attribute{MarkdownDescription: "Maximum nodes with autoscaling.", Optional: true},
						},
					},
				},
				"ha": schema.BoolAttribute{
					MarkdownDescription: "High-availability control plane.",
					Optional:            true,
					Computed:            true,
					PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
				},
			},
		},
	},
	path: func(m *KaaSResourceModel) string {
		return fmt.Sprintf("/projects/%s/providers/Aruba.Container/kaas/%s", m.ProjectID.ValueString(), m.Id.ValueString())
	},
	build: func(ctx context.Context, m *KaaSResourceModel, d *diag.Diagnostics) *aruba.KaaSV2 {
		var nw KaaSNetworkModel
		d.Append(m.Network.As(ctx, &nw, basetypes.ObjectAsOptions{})...)
		k := aruba.NewKaaSV2().InProject(aruba.URI("/projects/" + m.ProjectID.ValueString())).
			WithSubnet(aruba.URI(nw.SubnetUriRef.ValueString())).
			WithNodeSubnet(aruba.URI(nw.NodeCIDRUriRef.ValueString())).
			WithSecurityGroup(aruba.URI(nw.SecurityGroupUriRef.ValueString()))
		v2Meta(ctx, &m.V2CommonModel, d, func(n string) { k.Named(n) }, func(t ...string) { k.Tagged(t...) }, func(r aruba.Region) { k.InRegion(r) })
		if !nw.PodCIDR.IsNull() && !nw.PodCIDR.IsUnknown() && nw.PodCIDR.ValueString() != "" {
			k.WithPodCIDR(nw.PodCIDR.ValueString())
		}
		kaasMutable(ctx, k, m, d)
		return k
	},
	patch: func(ctx context.Context, k *aruba.KaaSV2, m *KaaSResourceModel, d *diag.Diagnostics) {
		k.Named(m.Name.ValueString()).RetaggedAs(ListToTags(ctx, m.Tags, d)...)
		kaasMutable(ctx, k, m, d)
	},
	toM: func(k *aruba.KaaSV2, m *KaaSResourceModel) {
		if bp := billingPeriodFromAPI(string(kaasBilling(k))); bp != "" {
			m.BillingPeriod = types.StringValue(bp)
		} else if m.BillingPeriod.IsUnknown() {
			m.BillingPeriod = types.StringNull()
		}
		m.ManagementIP = strOrNull(k.ManagementIP())
		m.Network = types.ObjectValueMust(kaasNetworkAttrTypes(), map[string]attr.Value{
			"subnet_uri_ref":         strOrNull(k.SubnetURI()),
			"node_cidr_uri_ref":      strOrNull(k.NodeSubnetURI()),
			"security_group_uri_ref": strOrNull(k.SecurityGroupURI()),
			"pod_cidr":               strOrNull(k.PodCIDR()),
			"vpc_uri":                strOrNull(k.VPCURI()),
			"node_cidr_address":      strOrNull(k.NodeCIDR()),
		})
		var prior KaaSSettingsModel
		if !m.Settings.IsNull() && !m.Settings.IsUnknown() {
			_ = m.Settings.As(context.Background(), &prior, basetypes.ObjectAsOptions{})
		}
		var pools []sdktypes.NodePoolPropertiesResponse
		if raw := k.Raw(); raw != nil {
			pools = raw.Properties.NodePools
		}
		m.Settings = types.ObjectValueMust(kaasSettingsAttrTypes(), map[string]attr.Value{
			"kubernetes_version": strOrNull(string(k.KubernetesVersion())),
			"node_pools":         nodePoolsToList(pools, prior.NodePools),
			"ha":                 types.BoolValue(k.HA()),
		})
	},
	enrich: func(ctx context.Context, c aruba.Client, k *aruba.KaaSV2, m *KaaSResourceModel) {
		if k.ManagementIP() == "" {
			if m.Kubeconfig.IsUnknown() {
				m.Kubeconfig = types.StringNull()
			}
			return
		}
		kb, err := c.FromContainerV2().KaaS().DownloadKubeconfig(ctx, k)
		switch {
		case err == nil && len(kb) > 0:
			if decoded, decErr := base64.StdEncoding.DecodeString(string(kb)); decErr == nil {
				m.Kubeconfig = types.StringValue(string(decoded))
			} else {
				m.Kubeconfig = types.StringValue(string(kb))
			}
		case m.Kubeconfig.IsUnknown():
			m.Kubeconfig = types.StringNull()
		}
	},
	create: func(ctx context.Context, c aruba.Client, k *aruba.KaaSV2) (*aruba.KaaSV2, error) {
		return c.FromContainerV2().KaaS().Create(ctx, k)
	},
	get: func(ctx context.Context, c aruba.Client, r aruba.Ref) (*aruba.KaaSV2, error) {
		return c.FromContainerV2().KaaS().Get(ctx, r)
	},
	update: func(ctx context.Context, c aruba.Client, k *aruba.KaaSV2) (*aruba.KaaSV2, error) {
		return c.FromContainerV2().KaaS().Update(ctx, k)
	},
	del: func(ctx context.Context, c aruba.Client, r aruba.Ref) error {
		return c.FromContainerV2().KaaS().Delete(ctx, r)
	},
}

func kaasBilling(k *aruba.KaaSV2) aruba.BillingPeriod {
	if raw := k.Raw(); raw != nil && raw.Properties.BillingPlan != nil && raw.Properties.BillingPlan.BillingPeriod != nil {
		return *raw.Properties.BillingPlan.BillingPeriod
	}
	return ""
}

// kaasMutable applies the fields that Update can change: Kubernetes version,
// node pools, HA and billing period.
func kaasMutable(ctx context.Context, k *aruba.KaaSV2, m *KaaSResourceModel, d *diag.Diagnostics) {
	var st KaaSSettingsModel
	d.Append(m.Settings.As(ctx, &st, basetypes.ObjectAsOptions{})...)
	var pools []KaaSNodePoolModel
	if !st.NodePools.IsNull() && !st.NodePools.IsUnknown() {
		d.Append(st.NodePools.ElementsAs(ctx, &pools, false)...)
	}
	if len(pools) == 0 {
		d.AddError("Missing Node Pools", "At least one node pool is required")
		return
	}
	k.WithKubernetesVersion(aruba.KubernetesVersion(st.KubernetesVersion.ValueString())).
		ReplaceNodePools(buildNodePools(pools)...)
	if !st.HA.IsNull() && !st.HA.IsUnknown() {
		k.WithHA(st.HA.ValueBool())
	}
	if !m.BillingPeriod.IsNull() && !m.BillingPeriod.IsUnknown() {
		k.BilledBy(aruba.BillingPeriod(m.BillingPeriod.ValueString()))
	}
}

// buildNodePools converts Terraform node pool models to aruba.NewNodePool() builders.
func buildNodePools(nodePoolModels []KaaSNodePoolModel) []*aruba.NodePool {
	pools := make([]*aruba.NodePool, len(nodePoolModels))
	for i, np := range nodePoolModels {
		pool := aruba.NewNodePool().
			Named(np.Name.ValueString()).
			WithCount(int(np.Nodes.ValueInt64())).
			OfInstance(aruba.NodePoolInstance(np.Instance.ValueString())).
			InZone(aruba.Zone(np.Zone.ValueString()))
		if !np.Autoscaling.IsNull() && np.Autoscaling.ValueBool() &&
			!np.MinCount.IsNull() && !np.MaxCount.IsNull() {
			pool = pool.WithAutoscaling(int(np.MinCount.ValueInt64()), int(np.MaxCount.ValueInt64()))
		}
		pools[i] = pool
	}
	return pools
}

// nodePoolsToList maps the node pools of the response. Optional attributes
// the configuration left unset (autoscaling false, no min/max) stay null, so
// the plan does not drift.
func nodePoolsToList(pools []sdktypes.NodePoolPropertiesResponse, prior types.List) types.List {
	objType := types.ObjectType{AttrTypes: nodePoolAttrTypes()}
	if len(pools) == 0 {
		if prior.IsNull() || prior.IsUnknown() {
			return types.ListNull(objType)
		}
		return prior
	}
	var priorPools []KaaSNodePoolModel
	if !prior.IsNull() && !prior.IsUnknown() {
		_ = prior.ElementsAs(context.Background(), &priorPools, false)
	}
	vals := make([]attr.Value, 0, len(pools))
	for i, np := range pools {
		var was *KaaSNodePoolModel
		if i < len(priorPools) {
			was = &priorPools[i]
		}
		instance, zone := "", ""
		if np.Instance != nil {
			instance = ptrToString(np.Instance.Name)
		}
		if np.DataCenter != nil {
			zone = ptrToString(np.DataCenter.Code)
		}
		nodes := int64(0)
		if np.Nodes != nil {
			nodes = int64(*np.Nodes)
		}
		autoscaling := types.BoolValue(np.Autoscaling)
		if !np.Autoscaling && (was == nil || was.Autoscaling.IsNull()) {
			autoscaling = types.BoolNull()
		}
		minC, maxC := types.Int64Null(), types.Int64Null()
		if np.MinCount != nil && (np.Autoscaling || (was != nil && !was.MinCount.IsNull())) {
			minC = types.Int64Value(int64(*np.MinCount))
		}
		if np.MaxCount != nil && (np.Autoscaling || (was != nil && !was.MaxCount.IsNull())) {
			maxC = types.Int64Value(int64(*np.MaxCount))
		}
		vals = append(vals, types.ObjectValueMust(nodePoolAttrTypes(), map[string]attr.Value{
			"name":        types.StringValue(ptrToString(np.Name)),
			"nodes":       types.Int64Value(nodes),
			"instance":    types.StringValue(instance),
			"zone":        types.StringValue(zone),
			"autoscaling": autoscaling,
			"min_count":   minC,
			"max_count":   maxC,
		}))
	}
	return types.ListValueMust(objType, vals)
}

// NewKaaSResource returns the arubacloud_kaas resource (KaaS 2.0).
func NewKaaSResource() resource.Resource {
	return newV2Resource[*aruba.KaaSV2, KaaSResourceModel](kaasSpec)()
}
