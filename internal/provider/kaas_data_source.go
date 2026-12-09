package provider

import (
	"context"
	"encoding/base64"
	"fmt"

	aruba "github.com/Arubacloud/sdk-go/pkg/aruba"
	sdktypes "github.com/Arubacloud/sdk-go/pkg/types"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

var _ datasource.DataSource = &KaaSDataSource{}

func NewKaaSDataSource() datasource.DataSource {
	return &KaaSDataSource{}
}

type KaaSDataSource struct {
	client *ArubaCloudClient
}

type KaaSDataSourceModel struct {
	Id            types.String `tfsdk:"id"`
	Uri           types.String `tfsdk:"uri"`
	Name          types.String `tfsdk:"name"`
	Location      types.String `tfsdk:"location"`
	Tags          types.List   `tfsdk:"tags"`
	ProjectID     types.String `tfsdk:"project_id"`
	BillingPeriod types.String `tfsdk:"billing_period"`
	ManagementIP  types.String `tfsdk:"management_ip"`
	Kubeconfig    types.String `tfsdk:"kubeconfig"`
	// Network fields (flattened)
	VpcUri              types.String `tfsdk:"vpc_uri"`
	SubnetUriRef        types.String `tfsdk:"subnet_uri_ref"`
	NodeCIDRUriRef      types.String `tfsdk:"node_cidr_uri_ref"`
	NodeCIDRAddress     types.String `tfsdk:"node_cidr_address"`
	SecurityGroupUriRef types.String `tfsdk:"security_group_uri_ref"`
	PodCIDR             types.String `tfsdk:"pod_cidr"`
	// Settings fields (flattened)
	KubernetesVersion types.String `tfsdk:"kubernetes_version"`
	NodePools         types.List   `tfsdk:"node_pools"`
	HA                types.Bool   `tfsdk:"ha"`
}

type NodePoolDataSourceModel struct {
	Name        types.String `tfsdk:"name"`
	Nodes       types.Int64  `tfsdk:"nodes"`
	Instance    types.String `tfsdk:"instance"`
	Zone        types.String `tfsdk:"zone"`
	Autoscaling types.Bool   `tfsdk:"autoscaling"`
	MinCount    types.Int64  `tfsdk:"min_count"`
	MaxCount    types.Int64  `tfsdk:"max_count"`
}

func (d *KaaSDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_kaas"
}

func (d *KaaSDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "**KaaS 2.0 (api-version 2.0) on Network V2, experimental.** Retrieves an existing KaaS cluster.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Unique identifier of the KaaS cluster to look up.",
				Required:            true,
			},
			"uri": schema.StringAttribute{
				MarkdownDescription: "Computed by the API. Full resource URI used as a reference value in other resources.",
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Display name for the KaaS cluster.",
				Computed:            true,
			},
			"location": schema.StringAttribute{
				MarkdownDescription: "Region identifier (e.g., `ITBG-Bergamo`). See the [available locations and zones](https://api.arubacloud.com/docs/metadata/#location-and-data-center).",
				Computed:            true,
			},
			"tags": schema.ListAttribute{
				ElementType:         types.StringType,
				MarkdownDescription: "List of string tags attached to the resource for filtering and organisation.",
				Computed:            true,
			},
			"project_id": schema.StringAttribute{
				MarkdownDescription: "ID of the project that owns this resource.",
				Required:            true,
			},
			"billing_period": schema.StringAttribute{
				MarkdownDescription: "Billing cycle. Accepted values: `Hour`, `Month`, `Year`.",
				Computed:            true,
			},
			"management_ip": schema.StringAttribute{
				MarkdownDescription: "Computed by the API. Management IP address of the cluster control plane.",
				Computed:            true,
			},
			"kubeconfig": schema.StringAttribute{
				MarkdownDescription: "Computed by the API. Kubeconfig YAML for kubectl access. Write-only — this value is sent to the API but is not returned in subsequent read responses.",
				Computed:            true,
				Sensitive:           true,
			},
			"vpc_uri": schema.StringAttribute{
				MarkdownDescription: "URI of the Network V2 VPC, derived from the load balancer subnet.",
				Computed:            true,
			},
			"subnet_uri_ref": schema.StringAttribute{
				MarkdownDescription: "URI of the Network V2 subnet of the load balancers (`network.subnet`).",
				Computed:            true,
			},
			"node_cidr_uri_ref": schema.StringAttribute{
				MarkdownDescription: "URI of the Network V2 subnet of the nodes (`network.nodeCidr`).",
				Computed:            true,
			},
			"node_cidr_address": schema.StringAttribute{
				MarkdownDescription: "CIDR of the node subnet.",
				Computed:            true,
			},
			"security_group_uri_ref": schema.StringAttribute{
				MarkdownDescription: "URI of the Network V2 security group of the nodes (`network.securityGroup`).",
				Computed:            true,
			},
			"pod_cidr": schema.StringAttribute{
				MarkdownDescription: "CIDR block used for pod networking within the cluster.",
				Computed:            true,
			},
			"kubernetes_version": schema.StringAttribute{
				MarkdownDescription: "Kubernetes version string (e.g., `1.28`). Available versions are listed in the ArubaCloud metadata API.",
				Computed:            true,
			},
			"node_pools": schema.ListNestedAttribute{
				MarkdownDescription: "Node pools that make up the cluster worker fleet.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							MarkdownDescription: "Display name for the node pool.",
							Computed:            true,
						},
						"nodes": schema.Int64Attribute{
							MarkdownDescription: "Number of worker nodes in the cluster.",
							Computed:            true,
						},
						"instance": schema.StringAttribute{
							MarkdownDescription: "Compute flavour for cluster nodes.",
							Computed:            true,
						},
						"zone": schema.StringAttribute{
							MarkdownDescription: "Datacenter zone code where the node pool is deployed.",
							Computed:            true,
						},
						"autoscaling": schema.BoolAttribute{
							MarkdownDescription: "Whether autoscaling is enabled for this node pool.",
							Computed:            true,
						},
						"min_count": schema.Int64Attribute{
							MarkdownDescription: "Minimum number of nodes when autoscaling is enabled.",
							Computed:            true,
						},
						"max_count": schema.Int64Attribute{
							MarkdownDescription: "Maximum number of nodes when autoscaling is enabled.",
							Computed:            true,
						},
					},
				},
			},
			"ha": schema.BoolAttribute{
				MarkdownDescription: "Whether the control plane is deployed in high-availability mode.",
				Computed:            true,
			},
		},
	}
}

func (d *KaaSDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*ArubaCloudClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *ArubaCloudClient, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}
	d.client = client
}

func (d *KaaSDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data KaaSDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := data.ProjectID.ValueString()
	kaasID := data.Id.ValueString()
	if projectID == "" || kaasID == "" {
		resp.Diagnostics.AddError(
			"Missing Required Fields",
			"Project ID and KaaS ID (id) are required to read the KaaS cluster",
		)
		return
	}

	ref := aruba.URI("/projects/" + projectID + "/providers/Aruba.Container/kaas/" + kaasID)
	kaas, err := d.client.Client.FromContainerV2().KaaS().Get(ctx, ref)
	if provErr := CheckResponseErr("read", "KaaS", err); provErr != nil {
		resp.Diagnostics.AddError("API Error", provErr.Error())
		return
	}

	data.Id = types.StringValue(kaas.ID())
	data.Uri = strVal(kaas.URI())
	data.Name = types.StringValue(kaas.Name())
	data.ProjectID = types.StringValue(projectID)
	data.Location = strOrNull(string(kaas.Region()))
	data.Tags = TagsToListPreserveNull(kaas.Tags(), data.Tags)
	data.BillingPeriod = strOrNull(billingPeriodFromAPI(string(kaasBilling(kaas))))
	data.ManagementIP = strOrNull(kaas.ManagementIP())
	data.VpcUri = strOrNull(kaas.VPCURI())
	data.SubnetUriRef = strOrNull(kaas.SubnetURI())
	data.NodeCIDRUriRef = strOrNull(kaas.NodeSubnetURI())
	data.NodeCIDRAddress = strOrNull(kaas.NodeCIDR())
	data.SecurityGroupUriRef = strOrNull(kaas.SecurityGroupURI())
	data.PodCIDR = strOrNull(kaas.PodCIDR())
	data.KubernetesVersion = strOrNull(string(kaas.KubernetesVersion()))
	data.HA = types.BoolValue(kaas.HA())

	nodePoolType := types.ObjectType{AttrTypes: nodePoolAttrTypes()}
	var pools []sdktypes.NodePoolPropertiesResponse
	if raw := kaas.Raw(); raw != nil {
		pools = raw.Properties.NodePools
	}
	data.NodePools = nodePoolsToList(pools, types.ListValueMust(nodePoolType, []attr.Value{}))
	if data.NodePools.IsNull() {
		data.NodePools = types.ListValueMust(nodePoolType, []attr.Value{})
	}

	data.Kubeconfig = types.StringNull()
	if kaas.ManagementIP() != "" {
		if kb, kerr := d.client.Client.FromContainerV2().KaaS().DownloadKubeconfig(ctx, kaas); kerr == nil && len(kb) > 0 {
			if decoded, decErr := base64.StdEncoding.DecodeString(string(kb)); decErr == nil {
				data.Kubeconfig = types.StringValue(string(decoded))
			} else {
				data.Kubeconfig = types.StringValue(string(kb))
			}
		}
	}

	tflog.Trace(ctx, "read a KaaS data source", map[string]interface{}{"kaas_id": kaasID})
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func ptrToString(s *string) string {
	if s != nil {
		return *s
	}
	return ""
}
