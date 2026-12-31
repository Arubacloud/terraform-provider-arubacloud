package provider

// Network V2 resources — experimental, provider 2.x. From provider 2.0 the
// network resources (arubacloud_vpc, _subnet, _securitygroup, _securityrule,
// _elasticip, _vpcpeering) are Network V2; arubacloud_router,
// _internetgateway and _networkinterface are new. The V1 network resources
// remain in the 1.x line.
//
// The nine V2 resources share one generic implementation (v2Resource): each
// resource only declares its specific attributes and how to map the plan to
// the SDK wrapper (sdk-go FromNetworkV2()) and back. Common attributes (id,
// uri, name, project_id, location, tags, state, timeout) and the
// create/wait/read/update/delete/import flow live here.

import (
	"context"
	"fmt"
	"strings"
	"time"

	aruba "github.com/Arubacloud/sdk-go/pkg/aruba"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// V2CommonModel holds the attributes shared by every V2 resource.
type V2CommonModel struct {
	Id        types.String `tfsdk:"id"`
	Uri       types.String `tfsdk:"uri"`
	Name      types.String `tfsdk:"name"`
	ProjectID types.String `tfsdk:"project_id"`
	Location  types.String `tfsdk:"location"`
	Tags      types.List   `tfsdk:"tags"`
	State     types.String `tfsdk:"state"`
	Timeout   types.String `tfsdk:"timeout"`
}

func (m *V2CommonModel) common() *V2CommonModel { return m }

type v2Model interface{ common() *V2CommonModel }

// v2ModelPtr lets generic code call common() on *M.
type v2ModelPtr[M any] interface {
	*M
	v2Model
}

// v2Wrapper is the subset of the sdk-go V2 wrappers used by the shared flow.
type v2Wrapper interface {
	aruba.Ref
	Name() string
	Tags() []string
	State() aruba.State
	Region() aruba.Region
	WaitUntilReady(ctx context.Context, opts ...aruba.WaitOption) error
}

// v2Spec describes one V2 resource.
type v2Spec[W v2Wrapper, M any] struct {
	typeName      string // e.g. "vpc_v2"
	kind          string // e.g. "VPC (V2)"
	description   string
	attrs         map[string]schema.Attribute
	nameImmutable bool // name forces replacement
	tagsImmutable bool // tags force replacement (no PUT)

	// importAttrs are the attributes set from the import ID, in order (last is "id").
	importAttrs []string

	// path returns the resource URI built from the model IDs (used when uri is unknown, e.g. after import).
	path func(m *M) string

	// banner prefixes the schema description; default is the Network V2 one.
	banner string

	build  func(ctx context.Context, m *M, d *diag.Diagnostics) W
	patch  func(ctx context.Context, w W, m *M, d *diag.Diagnostics) // nil = no Update API
	toM    func(w W, m *M)
	create func(ctx context.Context, c aruba.Client, w W) (W, error)
	get    func(ctx context.Context, c aruba.Client, ref aruba.Ref) (W, error)
	update func(ctx context.Context, c aruba.Client, w W) (W, error)
	del    func(ctx context.Context, c aruba.Client, ref aruba.Ref) error

	// updateInSteps, when set, replaces update for APIs that accept one change per request: it
	// brings current to desired with a sequence of updates, waiting for the resource after each
	// one and calling onStep with the resource as read, and returns the last resource read (also
	// on error). opts are the wait options.
	updateInSteps func(ctx context.Context, c aruba.Client, current, desired W, onStep func(W), opts []aruba.WaitOption) (W, error)

	// enrich, when set, completes the model after a read with data that needs
	// another API call (e.g. the KaaS kubeconfig); m still holds the previous values.
	enrich func(ctx context.Context, c aruba.Client, w W, m *M)
}

type v2Resource[W v2Wrapper, M any, PM v2ModelPtr[M]] struct {
	client *ArubaCloudClient
	spec   *v2Spec[W, M]
}

func newV2Resource[W v2Wrapper, M any, PM v2ModelPtr[M]](spec *v2Spec[W, M]) func() resource.Resource {
	return func() resource.Resource { return &v2Resource[W, M, PM]{spec: spec} }
}

func (r *v2Resource[W, M, PM]) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.spec.typeName
}

func (r *v2Resource[W, M, PM]) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	nameMods := []planmodifier.String{}
	nameDesc := "Name of the resource."
	if r.spec.nameImmutable {
		nameMods = append(nameMods, stringplanmodifier.RequiresReplace())
		nameDesc += " Changing this value forces a new resource."
	}
	tagMods := []planmodifier.List{}
	if r.spec.tagsImmutable {
		tagMods = append(tagMods, listplanmodifier.RequiresReplace())
	}
	attrs := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			MarkdownDescription: "Computed by the API. Unique identifier of the resource.",
			Computed:            true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"uri": schema.StringAttribute{
			MarkdownDescription: "Computed by the API. Full resource URI, used as reference in other V2 resources.",
			Computed:            true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		},
		"name": schema.StringAttribute{
			MarkdownDescription: nameDesc,
			Required:            true,
			PlanModifiers:       nameMods,
		},
		"project_id": schema.StringAttribute{
			MarkdownDescription: "ID of the project. Changing this value forces a new resource.",
			Required:            true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
		},
		"location": schema.StringAttribute{
			MarkdownDescription: "Optional region (e.g. `ITBG-Bergamo`). Changing this value forces a new resource.",
			Optional:            true,
			Computed:            true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace(), stringplanmodifier.UseStateForUnknown()},
		},
		"tags": schema.ListAttribute{
			ElementType:         types.StringType,
			MarkdownDescription: "Tags of the resource.",
			Optional:            true,
			PlanModifiers:       tagMods,
		},
		"state": schema.StringAttribute{
			MarkdownDescription: "Computed. Lifecycle state (`InCreation`, `Active`, `Updating`, `Deleting`, `Failed`, `Error`; Elastic IP `NotUsed`/`InUse`).",
			Computed:            true,
		},
		"timeout": schema.StringAttribute{
			MarkdownDescription: "Per-resource timeout override (Go duration, e.g. `\"15m\"`).",
			Optional:            true,
		},
	}
	for k, v := range r.spec.attrs {
		attrs[k] = v
	}
	banner := r.spec.banner
	if banner == "" {
		banner = "**Network V2 (api-version 2.0), experimental.** "
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: banner + r.spec.description,
		Attributes:          attrs,
	}
}

func (r *v2Resource[W, M, PM]) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*ArubaCloudClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *ArubaCloudClient, got: %T.", req.ProviderData))
		return
	}
	r.client = client
}

func (r *v2Resource[W, M, PM]) n() aruba.Client { return r.client.Client }

func (r *v2Resource[W, M, PM]) ref(m *M) aruba.Ref {
	c := PM(m).common()
	if !c.Uri.IsNull() && !c.Uri.IsUnknown() && c.Uri.ValueString() != "" {
		return aruba.URI(c.Uri.ValueString())
	}
	return aruba.URI(r.spec.path(m))
}

// toModel copies the common and the specific attributes from the wrapper.
func (r *v2Resource[W, M, PM]) toModel(w W, m *M) {
	c := PM(m).common()
	c.Id = types.StringValue(w.ID())
	c.Uri = strVal(w.URI())
	if w.Name() != "" {
		c.Name = types.StringValue(w.Name())
	}
	c.Tags = TagsToListPreserveNull(w.Tags(), c.Tags)
	c.State = types.StringValue(string(w.State()))
	if reg := string(w.Region()); reg != "" {
		c.Location = types.StringValue(reg)
	} else if c.Location.IsUnknown() {
		c.Location = types.StringNull()
	}
	r.spec.toM(w, m)
}

// readModel maps the wrapper to the model and runs the optional enrich hook.
func (r *v2Resource[W, M, PM]) readModel(ctx context.Context, w W, m *M) {
	r.toModel(w, m)
	if r.spec.enrich != nil {
		r.spec.enrich(ctx, r.n(), w, m)
	}
}

func (r *v2Resource[W, M, PM]) timeout(m *M) time.Duration {
	return effectiveTimeout(PM(m).common().Timeout, r.client.ResourceTimeout)
}

func (r *v2Resource[W, M, PM]) waitAndRefresh(ctx context.Context, w W, m *M, d *diag.Diagnostics) {
	if err := w.WaitUntilReady(ctx, sdkWaitOptions(r.timeout(m))...); err != nil {
		ReportWaitResult(d, err, r.spec.kind, w.ID())
		return
	}
	fresh, err := r.spec.get(ctx, r.n(), aruba.URI(w.URI()))
	if err != nil {
		tflog.Warn(ctx, fmt.Sprintf("Failed to refresh %s after write: %v", r.spec.kind, err))
		r.readModel(ctx, w, m)
		return
	}
	r.readModel(ctx, fresh, m)
}

func (r *v2Resource[W, M, PM]) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data M
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	w := r.spec.build(ctx, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	created, err := r.spec.create(ctx, r.n(), w)
	if provErr := CheckResponseErr("create", r.spec.kind, err); provErr != nil {
		resp.Diagnostics.AddError("API Error", provErr.Error())
		return
	}
	// Save the ID first so a wait timeout leaves a resource Terraform can reconcile.
	r.toModel(created, &data)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.waitAndRefresh(ctx, created, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *v2Resource[W, M, PM]) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data M
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	c := PM(&data).common()
	if c.Id.IsNull() || c.Id.ValueString() == "" {
		resp.State.RemoveResource(ctx)
		return
	}
	w, err := r.spec.get(ctx, r.n(), r.ref(&data))
	if provErr := CheckResponseErr("read", r.spec.kind, err); provErr != nil {
		if IsNotFound(provErr) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("API Error", provErr.Error())
		return
	}
	st := string(w.State())
	switch {
	case st == "Deleted":
		resp.State.RemoveResource(ctx)
		return
	case isFailedState(st):
		resp.Diagnostics.AddWarning("Resource in Failed State",
			fmt.Sprintf("%s %q is in a failure state (%s).", r.spec.kind, c.Id.ValueString(), st))
	case IsCreatingState(st) || st == "Updating":
		r.waitAndRefresh(ctx, w, &data, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
		resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
		return
	}
	r.readModel(ctx, w, &data)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *v2Resource[W, M, PM]) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state M
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	pc, sc := PM(&plan).common(), PM(&state).common()
	pc.Id, pc.Uri = sc.Id, sc.Uri

	if r.spec.patch == nil || r.spec.update == nil {
		// No Update API (immutable resource): only provider-side attributes change.
		pc.State = sc.State
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		return
	}
	w, err := r.spec.get(ctx, r.n(), r.ref(&state))
	if provErr := CheckResponseErr("read", r.spec.kind, err); provErr != nil {
		resp.Diagnostics.AddError("API Error", provErr.Error())
		return
	}
	if r.spec.updateInSteps != nil {
		r.updateInSteps(ctx, req, resp, w, &plan)
		return
	}
	r.spec.patch(ctx, w, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	updated, err := r.spec.update(ctx, r.n(), w)
	if provErr := CheckResponseErr("update", r.spec.kind, err); provErr != nil {
		resp.Diagnostics.AddError("API Error", provErr.Error())
		return
	}
	r.waitAndRefresh(ctx, updated, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// updateInSteps applies the plan with spec.updateInSteps, one change per request. After each
// completed step the state is saved with the resource as read, so that when a later step fails
// the state holds the changes already applied and the next plan shows only the rest.
func (r *v2Resource[W, M, PM]) updateInSteps(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse, current W, plan *M) {
	desired, err := r.spec.get(ctx, r.n(), aruba.URI(current.URI()))
	if provErr := CheckResponseErr("read", r.spec.kind, err); provErr != nil {
		resp.Diagnostics.AddError("API Error", provErr.Error())
		return
	}
	r.spec.patch(ctx, desired, plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	// until a step completes, a failure keeps the prior state
	resp.State.Raw = req.State.Raw.Copy()
	step := 0
	onStep := func(w W) {
		step++
		partial := *plan
		r.readModel(ctx, w, &partial)
		tflog.Info(ctx, fmt.Sprintf("%s %s: update step %d applied", r.spec.kind, w.ID(), step))
		resp.Diagnostics.Append(resp.State.Set(ctx, &partial)...)
	}
	final, err := r.spec.updateInSteps(ctx, r.n(), current, desired, onStep, sdkWaitOptions(r.timeout(plan)))
	if err != nil {
		if provErr := CheckResponseErr("update", r.spec.kind, err); provErr != nil {
			resp.Diagnostics.AddError("API Error", fmt.Sprintf("%s (after %d completed update steps)", provErr.Error(), step))
		} else {
			ReportWaitResult(&resp.Diagnostics, err, r.spec.kind, current.ID())
		}
		return
	}
	r.readModel(ctx, final, plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *v2Resource[W, M, PM]) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data M
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ref := r.ref(&data)
	id := PM(&data).common().Id.ValueString()
	gone := func(ctx context.Context) (bool, error) {
		w, getErr := r.spec.get(ctx, r.n(), ref)
		if provErr := CheckResponseErr("get", r.spec.kind, getErr); provErr != nil {
			if IsNotFound(provErr) {
				return true, nil
			}
			return false, provErr
		}
		return string(w.State()) == "Deleted", nil
	}
	start := time.Now()
	err := DeleteResourceWithRetry(ctx, func() error {
		return CheckResponseErrAsError("delete", r.spec.kind, r.spec.del(ctx, r.n(), ref))
	}, r.spec.kind, id, r.timeout(&data), gone)
	if err != nil {
		resp.Diagnostics.AddError("Error deleting "+r.spec.kind, err.Error())
		return
	}
	if err := WaitForResourceDeleted(ctx, gone, r.spec.kind, id, remainingTimeout(start, r.timeout(&data))); err != nil {
		resp.Diagnostics.AddError("Error waiting for "+r.spec.kind+" deletion", err.Error())
	}
}

func (r *v2Resource[W, M, PM]) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	format := "<" + strings.Join(r.spec.importAttrs, ">/<") + ">"
	parts, err := parseImportID(req.ID, format, strings.ReplaceAll(format, "_id", ""), len(r.spec.importAttrs))
	if err != nil {
		resp.Diagnostics.AddError("Invalid Import ID", err.Error())
		return
	}
	for i, a := range r.spec.importAttrs {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(a), parts[i])...)
	}
}

// ---- helpers for specs ----

const v2Base = "/projects/%s/providers/Aruba.Network"

func v2URI(projectID string, segs ...string) string {
	return fmt.Sprintf(v2Base, projectID) + "/" + strings.Join(segs, "/")
}

// v2Meta applies name, tags and location from the model; the setters are
// passed in because each wrapper has its own concrete chain type.
func v2Meta(ctx context.Context, c *V2CommonModel, d *diag.Diagnostics, named func(string), tagged func(...string), region func(aruba.Region)) {
	named(c.Name.ValueString())
	if tags := ListToTags(ctx, c.Tags, d); len(tags) > 0 {
		tagged(tags...)
	}
	if !c.Location.IsNull() && !c.Location.IsUnknown() && c.Location.ValueString() != "" {
		region(aruba.Region(c.Location.ValueString()))
	}
}

func strOrNull(s string) types.String { return strVal(s) }

func refsFromList(ctx context.Context, l types.List, d *diag.Diagnostics) []aruba.Ref {
	var out []aruba.Ref
	for _, u := range ListToTags(ctx, l, d) {
		out = append(out, aruba.URI(u))
	}
	return out
}

func listOrNull(vals []string, prior types.List) types.List {
	return TagsToListPreserveNull(vals, prior)
}

var (
	rrString = []planmodifier.String{stringplanmodifier.RequiresReplace()}
	rrKeep   = []planmodifier.String{stringplanmodifier.RequiresReplace(), stringplanmodifier.UseStateForUnknown()}
)
