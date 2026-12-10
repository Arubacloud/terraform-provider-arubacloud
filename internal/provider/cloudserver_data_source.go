package provider

import (
	"context"
	"fmt"

	aruba "github.com/Arubacloud/sdk-go/pkg/aruba"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ datasource.DataSource = &CloudServerDataSource{}

func NewCloudServerDataSource() datasource.DataSource {
	return &CloudServerDataSource{}
}

type CloudServerDataSource struct {
	client *ArubaCloudClient
}

type CloudServerDataSourceModel struct {
	Id                      types.String `tfsdk:"id"`
	Uri                     types.String `tfsdk:"uri"`
	Name                    types.String `tfsdk:"name"`
	Location                types.String `tfsdk:"location"`
	ProjectID               types.String `tfsdk:"project_id"`
	Zone                    types.String `tfsdk:"zone"`
	Tags                    types.List   `tfsdk:"tags"`
	BillingPeriod           types.String `tfsdk:"billing_period"`
	FlavorName              types.String `tfsdk:"flavor_name"`
	KeyPairUriRef           types.String `tfsdk:"key_pair_uri_ref"`
	BootVolumeUriRef        types.String `tfsdk:"boot_volume_uri_ref"`
	NetworkInterfaceUriRefs types.List   `tfsdk:"network_interface_uri_refs"`
	Interfaces              types.List   `tfsdk:"interfaces"`
}

func (d *CloudServerDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_cloudserver"
}

func (d *CloudServerDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computed := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{MarkdownDescription: "Computed by the API. " + desc, Computed: true}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "**Cloud Server 2.0 (api-version 2.0) on Network V2, experimental.** Retrieves read-only " +
			"information about an existing ArubaCloud Cloud Server.",
		Attributes: map[string]schema.Attribute{
			"id":         schema.StringAttribute{MarkdownDescription: "ID of the Cloud Server to look up.", Required: true},
			"project_id": schema.StringAttribute{MarkdownDescription: "ID of the project that owns the Cloud Server.", Required: true},
			"uri":        computed("Full resource URI."),
			"name":       computed("Display name."),
			"location":   computed("Region (e.g. `ITBG-Bergamo`)."),
			"zone":       computed("Data center zone (e.g. `ITBG-1`)."),
			"tags": schema.ListAttribute{ElementType: types.StringType, Computed: true,
				MarkdownDescription: "Computed by the API. Tags of the resource."},
			"billing_period":      computed("Billing cycle."),
			"flavor_name":         computed("Flavor (e.g. `CSO4A8`)."),
			"key_pair_uri_ref":    computed("URI of the SSH key pair."),
			"boot_volume_uri_ref": computed("URI of the boot block storage."),
			"network_interface_uri_refs": schema.ListAttribute{ElementType: types.StringType, Computed: true,
				MarkdownDescription: "Computed by the API. URIs of the Network V2 network interfaces of the server."},
			"interfaces": schema.ListNestedAttribute{
				MarkdownDescription: "Computed by the API. Connected interfaces, with VPC, subnet and private address " +
					"derived from each interface (interfaces may sit in different VPCs of the same project).",
				Computed: true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"uri":         computed("URI of the network interface."),
					"vpc_uri":     computed("URI of the VPC of the interface."),
					"subnet_uri":  computed("URI of the subnet of the interface."),
					"private_ip":  computed("Private address of the interface."),
					"mac_address": computed("MAC address of the interface."),
				}},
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
			"Unexpected Data Source Configure Type",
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
	projectID, id := data.ProjectID.ValueString(), data.Id.ValueString()
	if projectID == "" || id == "" {
		resp.Diagnostics.AddError("Missing Required Fields", "Project ID and Cloud Server ID are required to read the Cloud Server")
		return
	}
	cs, err := d.client.Client.FromComputeV2().CloudServers().Get(ctx,
		aruba.URI("/projects/"+projectID+"/providers/Aruba.Compute/cloudServers/"+id))
	if provErr := CheckResponseErr("read", "CloudServer", err); provErr != nil {
		resp.Diagnostics.AddError("API Error", provErr.Error())
		return
	}
	data.Id = types.StringValue(cs.ID())
	data.Uri = strVal(cs.URI())
	data.Name = types.StringValue(cs.Name())
	data.Location = strVal(string(cs.Region()))
	data.Zone = strVal(string(cs.Zone()))
	data.Tags = TagsToListPreserveNull(cs.Tags(), data.Tags)
	data.BillingPeriod = strVal(billingPeriodFromAPI(string(cs.BillingPeriod())))
	data.FlavorName = strVal(string(cs.Flavor()))
	data.KeyPairUriRef = strVal(cs.KeyPairURI())
	data.BootVolumeUriRef = strVal(cs.BootVolumeURI())
	nics, diags := types.ListValueFrom(ctx, types.StringType, cs.NetworkInterfaceURIs())
	resp.Diagnostics.Append(diags...)
	data.NetworkInterfaceUriRefs = nics
	data.Interfaces = cloudServerInterfaces(cs)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
