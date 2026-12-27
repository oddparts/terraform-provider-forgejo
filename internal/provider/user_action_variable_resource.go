package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"

	"codeberg.org/mvdkleijn/forgejo-sdk/forgejo/v3"
)

var (
	_ resource.Resource                = &userActionVariableResource{}
	_ resource.ResourceWithConfigure   = &userActionVariableResource{}
	_ resource.ResourceWithImportState = &userActionVariableResource{}
)

type userActionVariableResource struct {
	client *forgejo.Client
}

type userActionVariableResourceModel struct {
	Name types.String `tfsdk:"name"`
	Data types.String `tfsdk:"data"`
}

func (m *userActionVariableResourceModel) from(v *forgejo.ActionVariable) {
	if v == nil {
		return
	}
	// Preserve configured name casing, matching org and repo action variables.
	m.Data = types.StringValue(v.Data)
}

func (m *userActionVariableResourceModel) to(o *forgejo.CreateVariableOption) {
	if o == nil {
		return
	}
	o.Name = m.Name.ValueString()
	o.Data = m.Data.ValueString()
}

func (r *userActionVariableResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user_action_variable"
}

func (r *userActionVariableResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Forgejo user action variable resource for the authenticated user.",

		Attributes: map[string]schema.Attribute{
			"name": schema.StringAttribute{
				Description: "Name of the variable.",
				Required:    true,
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 255),
				},
			},
			"data": schema.StringAttribute{
				Description: "Data of the variable.",
				Required:    true,
			},
		},
	}
}

func (r *userActionVariableResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *userActionVariableResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	defer un(trace(ctx, "Create user action variable resource"))

	var data userActionVariableResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	opts := forgejo.CreateVariableOption{}
	data.to(&opts)
	if err := opts.Validate(); err != nil {
		resp.Diagnostics.AddError("Input validation error", err.Error())
		return
	}

	tflog.Info(ctx, "Create user action variable", map[string]any{
		"name": data.Name.ValueString(),
	})

	res, err := r.client.CreateUserActionVariable(opts)
	if err != nil {
		resp.Diagnostics.AddError("Unable to create user action variable", formatUserActionVariableError(data.Name.ValueString(), res, err))
		return
	}

	variable, _, diags := r.getVariable(ctx, data.Name.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	data.from(variable)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *userActionVariableResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	defer un(trace(ctx, "Read user action variable resource"))

	var data userActionVariableResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	variable, res, diags := r.getVariable(ctx, data.Name.ValueString())
	if res != nil && res.StatusCode == 404 {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	data.from(variable)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *userActionVariableResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	defer un(trace(ctx, "Update user action variable resource"))

	var (
		state userActionVariableResourceModel
		plan  userActionVariableResourceModel
	)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	opts := forgejo.CreateVariableOption{}
	plan.to(&opts)
	if err := opts.Validate(); err != nil {
		resp.Diagnostics.AddError("Input validation error", err.Error())
		return
	}

	tflog.Info(ctx, "Update user action variable", map[string]any{
		"old_name": state.Name.ValueString(),
		"new_name": plan.Name.ValueString(),
	})

	res, err := r.client.UpdateUserActionVariable(state.Name.ValueString(), opts)
	if err != nil {
		resp.Diagnostics.AddError("Unable to update user action variable", formatUserActionVariableError(state.Name.ValueString(), res, err))
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *userActionVariableResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	defer un(trace(ctx, "Delete user action variable resource"))

	var data userActionVariableResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	res, err := r.client.DeleteUserActionVariable(data.Name.ValueString())
	if err != nil {
		if res != nil && res.StatusCode == 404 {
			return
		}
		resp.Diagnostics.AddError("Unable to delete user action variable", formatUserActionVariableError(data.Name.ValueString(), res, err))
		return
	}
}

func (r *userActionVariableResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	defer un(trace(ctx, "Import user action variable resource"))

	name := strings.TrimSpace(req.ID)
	if name == "" || strings.Contains(name, "/") {
		resp.Diagnostics.AddError(
			"Unable to parse import identifier",
			fmt.Sprintf("Expected import identifier with format 'name', got: %q", req.ID),
		)
		return
	}

	variable, _, diags := r.getVariable(ctx, name)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state := userActionVariableResourceModel{
		Name: types.StringValue(name),
	}
	state.from(variable)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *userActionVariableResource) getVariable(ctx context.Context, name string) (*forgejo.ActionVariable, *forgejo.Response, diag.Diagnostics) {
	var diags diag.Diagnostics

	tflog.Info(ctx, "Read user action variable", map[string]any{
		"name": name,
	})

	variable, res, err := r.client.GetUserActionVariable(name)
	if err == nil {
		return variable, res, diags
	}

	diags.AddError("Unable to read user action variable", formatUserActionVariableError(name, res, err))
	return nil, res, diags
}

func formatUserActionVariableError(name string, res *forgejo.Response, err error) string {
	if res == nil {
		return fmt.Sprintf("Unknown error with nil response: %s", err)
	}
	switch res.StatusCode {
	case 400:
		return fmt.Sprintf("Bad request: %s", err)
	case 404:
		return fmt.Sprintf("User action variable with name '%s' not found: %s", name, err)
	case 409:
		return fmt.Sprintf("User action variable with name '%s' conflict: %s", name, err)
	default:
		return fmt.Sprintf("Unknown error (status %d): %s", res.StatusCode, err)
	}
}

func NewUserActionVariableResource() resource.Resource {
	return &userActionVariableResource{}
}
