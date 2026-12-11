package provider

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/Arubacloud/sdk-go/pkg/aruba"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/function"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Ensure ArubaCloudProvider satisfies various provider interfaces.
var _ provider.Provider = &ArubaCloudProvider{}
var _ provider.ProviderWithFunctions = &ArubaCloudProvider{}
var _ provider.ProviderWithEphemeralResources = &ArubaCloudProvider{}

// ArubaCloudProvider defines the provider implementation.
type ArubaCloudProvider struct {
	// version is set to the provider version on release, "dev" when the
	// provider is built and ran locally, and "test" when running acceptance
	// testing.
	version string
}

// ArubaCloudProviderModel describes the provider data model.
type ArubaCloudProviderModel struct {
	ClientID        types.String `tfsdk:"client_id"`
	ClientSecret    types.String `tfsdk:"client_secret"`
	ResourceTimeout types.String `tfsdk:"resource_timeout"`
	BaseURL         types.String `tfsdk:"base_url"`
	TokenIssuerURL  types.String `tfsdk:"token_issuer_url"`
	LogLevel        types.String `tfsdk:"log_level"`
}

func (p *ArubaCloudProvider) Metadata(ctx context.Context, req provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "arubacloud"
	resp.Version = p.version
}

func (p *ArubaCloudProvider) Schema(ctx context.Context, req provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Attributes: map[string]schema.Attribute{
			"client_id": schema.StringAttribute{
				MarkdownDescription: "Client ID for ArubaCloud OAuth2 authentication. Can also be set via the `ARUBACLOUD_CLIENT_ID` environment variable.",
				Optional:            true,
			},
			"client_secret": schema.StringAttribute{
				MarkdownDescription: "Client secret for ArubaCloud OAuth2 authentication. Can also be set via the `ARUBACLOUD_CLIENT_SECRET` environment variable.",
				Optional:            true,
				Sensitive:           true,
			},
			"resource_timeout": schema.StringAttribute{
				MarkdownDescription: "Timeout for waiting for resources to become active after creation (e.g., \"10m\", \"20m\", \"30m\"). This timeout applies to all resources that need to wait for active state. Default: \"30m\"",
				Optional:            true,
			},
			"base_url": schema.StringAttribute{
				MarkdownDescription: "(Optional) Override the ArubaCloud API base URL (advanced use only). Must use `https`; plain `http` is accepted only for `localhost`, `127.0.0.1` and `::1`.",
				Optional:            true,
			},
			"token_issuer_url": schema.StringAttribute{
				MarkdownDescription: "(Optional) Override the ArubaCloud token issuer URL (advanced use only). Must use `https`; plain `http` is accepted only for `localhost`, `127.0.0.1` and `::1`.",
				Optional:            true,
			},
			"log_level": schema.StringAttribute{
				MarkdownDescription: "(Optional) SDK log level for HTTP request/response tracing. " +
					"Accepted values (case-insensitive): `OFF`, `ERROR`, `WARN`, `INFO`, `DEBUG`, `TRACE`. " +
					"Default: `OFF` (no SDK logging, preserving existing behavior). " +
					"Set to `DEBUG` or `TRACE` to see full HTTP request/response detail in Terraform logs. " +
					"Can also be set via the `ARUBACLOUD_LOG_LEVEL` environment variable; the HCL attribute takes precedence. " +
					"SDK messages are emitted under the `arubacloud-sdk` subsystem and are subject to the `TF_LOG` filter — " +
					"both `log_level` and `TF_LOG` must permit a message for it to appear. " +
					"Note: the SDK already redacts `Authorization` headers, but request/response bodies " +
					"may contain sensitive data — avoid committing debug logs to version control.",
				Optional: true,
			},
		},
	}
}

func (p *ArubaCloudProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {

	// Default values to environment variables, but override with Terraform configuration value if set.
	clientID := os.Getenv("ARUBACLOUD_CLIENT_ID")
	clientSecret := os.Getenv("ARUBACLOUD_CLIENT_SECRET")
	tokenIssuerURL := os.Getenv("ARUBACLOUD_TOKEN_ISSUER_URL")
	logLevelStr := os.Getenv("ARUBACLOUD_LOG_LEVEL")

	// Retrieve provider data from configuration
	var config ArubaCloudProviderModel
	diags := req.Config.Get(ctx, &config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !config.ClientID.IsNull() {
		clientID = config.ClientID.ValueString()
	}

	if !config.ClientSecret.IsNull() {
		clientSecret = config.ClientSecret.ValueString()
	}

	if !config.TokenIssuerURL.IsNull() && config.TokenIssuerURL.ValueString() != "" {
		tokenIssuerURL = config.TokenIssuerURL.ValueString()
	}

	if !config.LogLevel.IsNull() && config.LogLevel.ValueString() != "" {
		logLevelStr = config.LogLevel.ValueString()
	}

	if clientID == "" {
		resp.Diagnostics.AddAttributeError(
			path.Root("client_id"),
			"Unknown ArubaCloud Client ID",
			"The provider cannot create the ArubaCloud API client as there is an unknown configuration value for the client ID. "+
				"Either target apply the source of the value first, set the value statically in the configuration, or use the ARUBACLOUD_CLIENT_ID environment variable.",
		)
	}

	if clientSecret == "" {
		resp.Diagnostics.AddAttributeError(
			path.Root("client_secret"),
			"Unknown ArubaCloud Client Secret",
			"The provider cannot create the ArubaCloud API client as there is an unknown configuration value for the client secret. "+
				"Either target apply the source of the value first, set the value statically in the configuration, or use the ARUBACLOUD_CLIENT_SECRET environment variable.",
		)
	}

	if resp.Diagnostics.HasError() {
		return
	}

	// Parse log level — invalid values produce a warning and fall back to Off (no SDK logging).
	logLevel, err := ParseLogLevel(logLevelStr)
	if err != nil {
		resp.Diagnostics.AddWarning(
			"Invalid log_level value",
			fmt.Sprintf("%s. SDK logging disabled. Set log_level to one of: OFF, ERROR, WARN, INFO, DEBUG, TRACE.", err),
		)
		logLevel = LogLevelOff
	}

	// Register the arubacloud-sdk tflog subsystem so its output can be filtered
	// independently via TF_LOG_PROVIDER_ARUBACLOUD_SDK.
	ctx = tflog.NewSubsystem(ctx, subsystemName)

	// Create SDK client with credentials using DefaultOptions
	options := aruba.DefaultOptions(clientID, clientSecret)
	options = options.WithCustomLogger(newSDKLogAdapter(ctx, logLevel))
	options = options.WithUserAgent(fmt.Sprintf("terraform-provider-arubacloud@%s", p.version))

	// Optionally override base URL and token issuer
	if !config.BaseURL.IsNull() && config.BaseURL.ValueString() != "" {
		options = options.WithBaseURL(config.BaseURL.ValueString())
	}

	if tokenIssuerURL != "" {
		options = options.WithTokenIssuerURL(tokenIssuerURL)
	}

	sdkClient, err := aruba.NewClient(options)
	if err != nil {
		resp.Diagnostics.AddError(
			"Failed to create ArubaCloud SDK client",
			NewTransportError("create", "Provider.go", err).Error(),
		)
		return
	}

	// Parse timeout configuration with default (30 minutes - covers long-running resources like KaaS and ContainerRegistry)
	resourceTimeout := parseTimeout(config.ResourceTimeout, 30*time.Minute, resp.Diagnostics)

	// Create a new ArubaCloud client using the SDK client
	client := &ArubaCloudClient{
		ClientID:        clientID,
		ClientSecret:    clientSecret,
		Client:          sdkClient,
		ResourceTimeout: resourceTimeout,
	}

	resp.DataSourceData = client
	resp.ResourceData = client
}

// parseTimeout parses a timeout string (e.g., "5m", "10m") and returns the duration.
// If the string is empty, returns the default duration.
// If the string is invalid, adds a warning diagnostic and returns the default duration.
func parseTimeout(timeoutStr types.String, defaultDuration time.Duration, diags diag.Diagnostics) time.Duration {
	if timeoutStr.IsNull() || timeoutStr.IsUnknown() || timeoutStr.ValueString() == "" {
		return defaultDuration
	}

	duration, err := time.ParseDuration(timeoutStr.ValueString())
	if err != nil {
		diags.AddWarning(
			"Invalid timeout value",
			fmt.Sprintf("Could not parse %q as a duration (e.g. \"5m\", \"10m\"). Using default of %s. Error: %s", timeoutStr.ValueString(), defaultDuration, err),
		)
		return defaultDuration
	}

	return duration
}

// ArubaCloudClient wraps the SDK client with API credentials and timeout configuration.
type ArubaCloudClient struct {
	ClientID        string
	ClientSecret    string
	Client          aruba.Client
	ResourceTimeout time.Duration
}

func (p *ArubaCloudProvider) Resources(ctx context.Context) []func() resource.Resource {

	return []func() resource.Resource{
		NewProjectResource,
		NewCloudServerResource,
		NewKeypairResource,
		NewElasticIPResource,
		NewBlockStorageResource,
		NewSnapshotResource,
		NewVPCResource,
		NewVPNTunnelResource,
		NewVPNRouteResource,
		NewSubnetResource,
		NewSecurityGroupResource,
		NewSecurityRuleResource,
		NewVpcPeeringResource,
		NewVpcPeeringRouteResource,
		NewKaaSResource,
		NewContainerRegistryResource,
		NewBackupResource,
		NewRestoreResource,
		NewDBaaSResource,
		NewDatabaseResource,
		NewDatabaseGrantResource,
		NewDatabaseBackupResource,
		NewDBaaSUserResource,
		NewScheduleJobResource,
		NewKMSResource,
	}

}

func (p *ArubaCloudProvider) EphemeralResources(ctx context.Context) []func() ephemeral.EphemeralResource {
	return []func() ephemeral.EphemeralResource{}
}

func (p *ArubaCloudProvider) DataSources(ctx context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		NewProjectDataSource,
		NewBlockStorageDataSource,
		NewSnapshotDataSource,
		NewVPCDataSource,
		NewKeypairDataSource,
		NewCloudServerDataSource,
		NewSubnetDataSource,
		NewElasticIPDataSource,
		NewSecurityGroupDataSource,
		NewSecurityRuleDataSource,
		NewVPCPeeringDataSource,
		NewVPCPeeringRouteDataSource,
		NewKaaSDataSource,
		NewContainerRegistryDataSource,
		NewBackupDataSource,
		NewDatabaseDataSource,
		NewDatabaseBackupDataSource,
		NewDatabaseGrantDataSource,
		NewDBaaSDataSource,
		NewDBaaSUserDataSource,
		NewKMSDataSource,
		NewRestoreDataSource,
		NewScheduleJobDataSource,
		NewVPNRouteDataSource,
		NewVPNTunnelDataSource,
	}
}

func (p *ArubaCloudProvider) Functions(ctx context.Context) []func() function.Function {
	return []func() function.Function{}
}

func New(version string) func() provider.Provider {
	return func() provider.Provider {
		return &ArubaCloudProvider{
			version: version,
		}
	}
}
