package provider

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"codeberg.org/mvdkleijn/forgejo-sdk/forgejo/v3"
)

var (
	_ resource.Resource                = &tagProtectionResource{}
	_ resource.ResourceWithConfigure   = &tagProtectionResource{}
	_ resource.ResourceWithImportState = &tagProtectionResource{}
)

type tagProtectionResource struct {
	client *forgejo.Client
}

type tagProtectionResourceModel struct {
	ID                 types.Int64  `tfsdk:"id"`
	RepositoryID       types.Int64  `tfsdk:"repository_id"`
	NamePattern        types.String `tfsdk:"name_pattern"`
	WhitelistUsernames types.Set    `tfsdk:"whitelist_usernames"`
	WhitelistTeams     types.Set    `tfsdk:"whitelist_teams"`
}

func (r *tagProtectionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_tag_protection"
}

func (r *tagProtectionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Forgejo tag protection resource.",

		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				Description: "Numeric identifier of the tag protection rule.",
				Computed:    true,
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"repository_id": schema.Int64Attribute{
				Description: "Numeric identifier of the repository. Changing this forces a new resource to be created.",
				Required:    true,
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.RequiresReplace(),
				},
			},
			"name_pattern": schema.StringAttribute{
				Description: "Glob pattern matching protected tag names.",
				Required:    true,
			},
			"whitelist_usernames": schema.SetAttribute{
				Description: "Whitelisted users allowed to create matching tags.",
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Default: setdefault.StaticValue(
					types.SetValueMust(types.StringType, []attr.Value{}),
				),
			},
			"whitelist_teams": schema.SetAttribute{
				Description: "Whitelisted teams allowed to create matching tags.",
				Optional:    true,
				Computed:    true,
				ElementType: types.StringType,
				Default: setdefault.StaticValue(
					types.SetValueMust(types.StringType, []attr.Value{}),
				),
			},
		},
	}
}

func (r *tagProtectionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}

	client, ok := req.ProviderData.(*forgejo.Client)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf(
				"Expected *forgejo.Client, got: %T. Please report this issue to the provider developers.",
				req.ProviderData,
			),
		)
		return
	}

	r.client = client
}

func (r *tagProtectionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	defer un(trace(ctx, "Create tag protection resource"))

	var (
		repo repositoryResourceModel
		data tagProtectionResourceModel
	)

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	rep, diags := getRepositoryByID(ctx, r.client, data.RepositoryID.ValueInt64())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	repo.from(rep)

	opts, diags := r.toCreateOption(ctx, &data)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Info(ctx, "Create tag protection", map[string]any{
		"repository_id":    data.RepositoryID.ValueInt64(),
		"repository_owner": repo.Owner.ValueString(),
		"repository_name":  repo.Name.ValueString(),
		"name_pattern":     opts.NamePattern,
	})

	protection, res, err := r.client.CreateTagProtection(
		repo.Owner.ValueString(),
		repo.Name.ValueString(),
		opts,
	)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create tag protection", formatTagProtectionError(res, err))
		return
	}

	resp.Diagnostics.Append(r.from(protection, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *tagProtectionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	defer un(trace(ctx, "Read tag protection resource"))

	var (
		repo repositoryResourceModel
		data tagProtectionResourceModel
	)

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	rep, diags := getRepositoryByID(ctx, r.client, data.RepositoryID.ValueInt64())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	repo.from(rep)

	protection, res, err := r.client.GetTagProtection(
		repo.Owner.ValueString(),
		repo.Name.ValueString(),
		data.ID.ValueInt64(),
	)
	if err != nil {
		if res != nil && res.StatusCode == 404 {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Unable to read tag protection", formatTagProtectionError(res, err))
		return
	}

	resp.Diagnostics.Append(r.from(protection, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *tagProtectionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	defer un(trace(ctx, "Update tag protection resource"))

	var (
		repo repositoryResourceModel
		data tagProtectionResourceModel
	)

	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	rep, diags := getRepositoryByID(ctx, r.client, data.RepositoryID.ValueInt64())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	repo.from(rep)

	opts, diags := r.toEditOption(ctx, &data)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Info(ctx, "Update tag protection", map[string]any{
		"id":               data.ID.ValueInt64(),
		"repository_id":    data.RepositoryID.ValueInt64(),
		"repository_owner": repo.Owner.ValueString(),
		"repository_name":  repo.Name.ValueString(),
		"name_pattern":     *opts.NamePattern,
	})

	protection, res, err := r.client.EditTagProtection(
		repo.Owner.ValueString(),
		repo.Name.ValueString(),
		data.ID.ValueInt64(),
		opts,
	)
	if err != nil {
		resp.Diagnostics.AddError("Unable to update tag protection", formatTagProtectionError(res, err))
		return
	}

	resp.Diagnostics.Append(r.from(protection, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *tagProtectionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	defer un(trace(ctx, "Delete tag protection resource"))

	var (
		repo repositoryResourceModel
		data tagProtectionResourceModel
	)

	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	rep, diags := getRepositoryByID(ctx, r.client, data.RepositoryID.ValueInt64())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	repo.from(rep)

	res, err := r.client.DeleteTagProtection(
		repo.Owner.ValueString(),
		repo.Name.ValueString(),
		data.ID.ValueInt64(),
	)
	if err != nil {
		if res != nil && res.StatusCode == 404 {
			return
		}
		resp.Diagnostics.AddError("Unable to delete tag protection", formatTagProtectionError(res, err))
		return
	}
}

func (r *tagProtectionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	defer un(trace(ctx, "Import tag protection resource"))

	owner, repo, id, err := parseTagProtectionImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Unable to parse import identifier", err.Error())
		return
	}

	repository, diags := getRepositoryByName(ctx, r.client, owner, repo)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	protection, res, err := r.client.GetTagProtection(owner, repo, id)
	if err != nil {
		resp.Diagnostics.AddError("Unable to read tag protection", formatTagProtectionError(res, err))
		return
	}

	data := tagProtectionResourceModel{
		RepositoryID: types.Int64Value(repository.ID),
	}
	resp.Diagnostics.Append(r.from(protection, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func parseTagProtectionImportID(id string) (string, string, int64, error) {
	parts := strings.Split(id, "/")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return "", "", 0, fmt.Errorf("expected import identifier with format 'owner/repo/id', got %q", id)
	}
	tagID, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || tagID <= 0 {
		return "", "", 0, fmt.Errorf("expected positive numeric tag protection id in 'owner/repo/id', got %q", id)
	}
	return parts[0], parts[1], tagID, nil
}

func formatTagProtectionError(res *forgejo.Response, err error) string {
	if res == nil {
		return fmt.Sprintf("Unknown error with nil response: %s", err)
	}
	switch res.StatusCode {
	case 403:
		return fmt.Sprintf("Forbidden: %s", err)
	case 404:
		return fmt.Sprintf("Not found: %s", err)
	case 422:
		return fmt.Sprintf("Input validation error: %s", err)
	case 423:
		return fmt.Sprintf("Repository is archived: %s", err)
	default:
		return fmt.Sprintf("Unknown error (status %d): %s", res.StatusCode, err)
	}
}

func (r *tagProtectionResource) toCreateOption(ctx context.Context, data *tagProtectionResourceModel) (forgejo.CreateTagProtectionOption, diag.Diagnostics) {
	var diags diag.Diagnostics
	usernames := []string{}
	teams := []string{}
	if !data.WhitelistUsernames.IsNull() && !data.WhitelistUsernames.IsUnknown() {
		diags.Append(data.WhitelistUsernames.ElementsAs(ctx, &usernames, false)...)
	}
	if !data.WhitelistTeams.IsNull() && !data.WhitelistTeams.IsUnknown() {
		diags.Append(data.WhitelistTeams.ElementsAs(ctx, &teams, false)...)
	}
	return forgejo.CreateTagProtectionOption{
		NamePattern:        data.NamePattern.ValueString(),
		WhitelistUsernames: usernames,
		WhitelistTeams:     teams,
	}, diags
}

func (r *tagProtectionResource) toEditOption(ctx context.Context, data *tagProtectionResourceModel) (forgejo.EditTagProtectionOption, diag.Diagnostics) {
	var diags diag.Diagnostics
	namePattern := data.NamePattern.ValueString()
	usernames := []string{}
	teams := []string{}
	if !data.WhitelistUsernames.IsNull() && !data.WhitelistUsernames.IsUnknown() {
		diags.Append(data.WhitelistUsernames.ElementsAs(ctx, &usernames, false)...)
	}
	if !data.WhitelistTeams.IsNull() && !data.WhitelistTeams.IsUnknown() {
		diags.Append(data.WhitelistTeams.ElementsAs(ctx, &teams, false)...)
	}
	return forgejo.EditTagProtectionOption{
		NamePattern:        &namePattern,
		WhitelistUsernames: usernames,
		WhitelistTeams:     teams,
	}, diags
}

func (r *tagProtectionResource) from(protection *forgejo.TagProtection, data *tagProtectionResourceModel) (diags diag.Diagnostics) {
	if protection == nil || data == nil {
		return diags
	}
	data.ID = types.Int64Value(protection.ID)
	data.NamePattern = types.StringValue(protection.NamePattern)

	var d diag.Diagnostics
	data.WhitelistUsernames, d = stringSliceToSetValue(protection.WhitelistUsernames)
	diags.Append(d...)
	data.WhitelistTeams, d = stringSliceToSetValue(protection.WhitelistTeams)
	diags.Append(d...)
	return diags
}

func stringSliceToSetValue(slice []string) (types.Set, diag.Diagnostics) {
	elements := make([]attr.Value, len(slice))
	for i, v := range slice {
		elements[i] = types.StringValue(v)
	}
	return types.SetValue(types.StringType, elements)
}

func NewTagProtectionResource() resource.Resource {
	return &tagProtectionResource{}
}
