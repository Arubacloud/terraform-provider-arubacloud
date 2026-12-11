package provider

import (
	"context"
	"fmt"

	aruba "github.com/Arubacloud/sdk-go/pkg/aruba"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

type CloudServerDataSourceModel struct {
	Id        types.String `tfsdk:"id"`
	Uri       types.String `tfsdk:"uri"`
	PrivateIP types.String `tfsdk:"private_ip"`
	Name      types.String `tfsdk:"name"`
	Location  types.String `tfsdk:"location"`
	ProjectID types.String `tfsdk:"project_id"`
	Zone      types.String `tfsdk:"zone"`
	Tags      types.List   `tfsdk:"tags"`
	// Network fields (flattened from Network object)
	VpcUriRef            types.String `tfsdk:"vpc_uri_ref"`
	ElasticIpUriRef      types.String `tfsdk:"elastic_ip_uri_ref"`
	SubnetUriRefs        types.List   `tfsdk:"subnet_uri_refs"`
	SecurityGroupUriRefs types.List   `tfsdk:"securitygroup_uri_refs"`
	// Settings fields (flattened from Settings object)
	FlavorName    types.String `tfsdk:"flavor_name"`
	KeyPairUriRef types.String `tfsdk:"key_pair_uri_ref"`
	UserData      types.String `tfsdk:"user_data"`
	// Storage fields (flattened from Storage object)
	BootVolumeUriRef types.String `tfsdk:"boot_volume_uri_ref"`
}

type CloudServerDataSource struct {
	client *ArubaCloudClient
}

var _ datasource.DataSource = &CloudServerDataSource{}

func NewCloudServerDataSource() datasource.DataSource {
	return &CloudServerDataSource{}
}

func (d *CloudServerDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloudserver"
}

func (d *CloudServerDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Retrieves read-only information about an existing ArubaCloud CloudServer virtual machine.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Computed by the API. Unique identifier for the resource.",
				Required:            true,
			},
			"uri": schema.StringAttribute{
				MarkdownDescription: "Computed by the API. Full resource URI.",
				Computed:            true,
			},
			"private_ip": schema.StringAttribute{
				MarkdownDescription: "DHCP-assigned private IPv4 address of the CloudServer, as returned by the API.",
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Display name for the CloudServer.",
				Computed:            true,
			},
			"location": schema.StringAttribute{
				MarkdownDescription: "Region identifier for the resource (e.g., `ITBG-Bergamo`).",
				Computed:            true,
			},
			"project_id": schema.StringAttribute{
				MarkdownDescription: "ID of the project that owns this resource.",
				Required:            true,
			},
			"zone": schema.StringAttribute{
				MarkdownDescription: "Availability zone within the region (e.g., `ITBG-1`).",
				Computed:            true,
			},
			"tags": schema.ListAttribute{
				ElementType:         types.StringType,
				MarkdownDescription: "List of string tags attached to the resource for filtering and organisation.",
				Computed:            true,
			},
			"vpc_uri_ref": schema.StringAttribute{
				MarkdownDescription: "URI of the VPC attached to this CloudServer.",
				Computed:            true,
			},
			"elastic_ip_uri_ref": schema.StringAttribute{
				MarkdownDescription: "URI of the Elastic IP associated with this CloudServer, if any.",
				Computed:            true,
			},
			"subnet_uri_refs": schema.ListAttribute{
				ElementType:         types.StringType,
				MarkdownDescription: "List of subnet URIs attached to this CloudServer.",
				Computed:            true,
			},
			"securitygroup_uri_refs": schema.ListAttribute{
				ElementType:         types.StringType,
				MarkdownDescription: "List of security group URIs applied to this CloudServer.",
				Computed:            true,
			},
			"flavor_name": schema.StringAttribute{
				MarkdownDescription: "Compute flavour name (e.g., `CSO4A8` for 4 vCPU / 8 GB RAM).",
				Computed:            true,
			},
			"key_pair_uri_ref": schema.StringAttribute{
				MarkdownDescription: "URI of the SSH key pair injected at boot.",
				Computed:            true,
			},
			"user_data": schema.StringAttribute{
				MarkdownDescription: "Cloud-Init configuration passed to the instance at first boot. Sensitive — stored in Terraform state but redacted from plan output.",
				Computed:            true,
				Sensitive:           true,
			},
			"boot_volume_uri_ref": schema.StringAttribute{
				MarkdownDescription: "URI of the bootable block storage volume.",
				Computed:            true,
			},
		},
	}
}

func (d *CloudServerDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*ArubaCloudClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected DataSource Configure Type",
			fmt.Sprintf("Expected *ArubaCloudClient, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}
	d.client = client
}

func (d *CloudServerDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data CloudServerDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := data.ProjectID.ValueString()
	serverID := data.Id.ValueString()
	if projectID == "" || serverID == "" {
		resp.Diagnostics.AddError("Missing Required Fields", "Project ID and CloudServer ID are required to read the cloud server")
		return
	}

	ref := aruba.URI("/projects/" + projectID + "/compute/cloudServers/" + serverID)
	server, err := d.client.Client.FromCompute().CloudServers().Get(ctx, ref)
	if provErr := CheckResponseErr("read", "Cloudserver", err); provErr != nil {
		resp.Diagnostics.AddError("API Error", provErr.Error())
		return
	}

	data.Id = types.StringValue(server.ID())
	if uri := server.URI(); uri != "" {
		data.Uri = types.StringValue(uri)
	} else {
		data.Uri = types.StringNull()
	}
	if ip := server.PrivateIP(); ip != "" {
		data.PrivateIP = types.StringValue(ip)
	} else {
		data.PrivateIP = types.StringNull()
	}
	data.Name = types.StringValue(server.Name())
	data.ProjectID = types.StringValue(projectID)
	data.Tags = TagsToListPreserveNull(server.Tags(), data.Tags)
	data.FlavorName = types.StringValue(string(server.Flavor()))
	data.VpcUriRef = types.StringValue(server.VPC())
	data.BootVolumeUriRef = types.StringValue(server.BootVolume())
	data.KeyPairUriRef = types.StringValue(server.KeyPair())
	data.ElasticIpUriRef = types.StringNull()
	data.UserData = types.StringNull()

	raw := server.Raw()
	if raw != nil {
		if raw.Metadata.LocationResponse != nil {
			data.Location = types.StringValue(string(raw.Metadata.LocationResponse.Value))
		} else {
			data.Location = types.StringNull()
		}
		data.Zone = types.StringNull() // Zone not reliably returned; set null to avoid drift
	}

	// Subnets — not reliably mapped from API response; set empty list.
	data.SubnetUriRefs = types.ListValueMust(types.StringType, []attr.Value{})
	data.SecurityGroupUriRefs = types.ListValueMust(types.StringType, []attr.Value{})

	tflog.Trace(ctx, "read a CloudServer data source", map[string]interface{}{"server_id": serverID})
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
