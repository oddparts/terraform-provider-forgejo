package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"codeberg.org/mvdkleijn/forgejo-sdk/forgejo/v3"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"
)

func TestUserActionVariableCRUDLifecycle(t *testing.T) {
	t.Parallel()

	var (
		value   string
		deleted bool
	)
	client := actionVariableTestClient(t, func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case http.MethodPost:
			require.Equal(t, "/api/v1/user/actions/variables/CI_POOL", req.URL.Path)
			var opt forgejo.CreateVariableOption
			require.NoError(t, json.NewDecoder(req.Body).Decode(&opt))
			value = opt.Data
			w.WriteHeader(http.StatusNoContent)
		case http.MethodGet:
			require.Equal(t, "/api/v1/user/actions/variables/CI_POOL", req.URL.Path)
			require.NoError(t, json.NewEncoder(w).Encode(forgejo.ActionVariable{
				OwnerID: 1,
				Name:    "CI_POOL",
				Data:    value,
			}))
		case http.MethodPut:
			require.Equal(t, "/api/v1/user/actions/variables/CI_POOL", req.URL.Path)
			var opt forgejo.CreateVariableOption
			require.NoError(t, json.NewDecoder(req.Body).Decode(&opt))
			value = opt.Data
			w.WriteHeader(http.StatusNoContent)
		case http.MethodDelete:
			require.Equal(t, "/api/v1/user/actions/variables/CI_POOL", req.URL.Path)
			deleted = true
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected %s %s", req.Method, req.URL.Path)
		}
	})

	r := &userActionVariableResource{client: client}
	state := actionVariableTestState(t, r)

	createModel := userActionVariableResourceModel{
		Name: types.StringValue("CI_POOL"),
		Data: types.StringValue("shared"),
	}
	plan := tfsdk.Plan{Schema: state.Schema}
	require.False(t, plan.Set(t.Context(), &createModel).HasError())

	createResp := resource.CreateResponse{State: state}
	r.Create(t.Context(), resource.CreateRequest{Plan: plan}, &createResp)
	require.False(t, createResp.Diagnostics.HasError(), "%v", createResp.Diagnostics)

	var got userActionVariableResourceModel
	require.False(t, createResp.State.Get(t.Context(), &got).HasError())
	require.Equal(t, "CI_POOL", got.Name.ValueString())
	require.Equal(t, "shared", got.Data.ValueString())

	readResp := resource.ReadResponse{State: createResp.State}
	r.Read(t.Context(), resource.ReadRequest{State: createResp.State}, &readResp)
	require.False(t, readResp.Diagnostics.HasError(), "%v", readResp.Diagnostics)

	updateModel := userActionVariableResourceModel{
		Name: types.StringValue("CI_POOL"),
		Data: types.StringValue("dedicated"),
	}
	updatePlan := tfsdk.Plan{Schema: state.Schema}
	require.False(t, updatePlan.Set(t.Context(), &updateModel).HasError())

	updateResp := resource.UpdateResponse{State: readResp.State}
	r.Update(t.Context(), resource.UpdateRequest{Plan: updatePlan, State: readResp.State}, &updateResp)
	require.False(t, updateResp.Diagnostics.HasError(), "%v", updateResp.Diagnostics)
	require.Equal(t, "dedicated", value)

	var deleteResp resource.DeleteResponse
	r.Delete(t.Context(), resource.DeleteRequest{State: updateResp.State}, &deleteResp)
	require.False(t, deleteResp.Diagnostics.HasError(), "%v", deleteResp.Diagnostics)
	require.True(t, deleted)
}

func TestUserActionVariableReadRemovesMissingResource(t *testing.T) {
	t.Parallel()

	client := actionVariableTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"message":"not found"}`)
	})

	r := &userActionVariableResource{client: client}
	state := actionVariableTestState(t, r)
	require.False(t, state.Set(t.Context(), &userActionVariableResourceModel{
		Name: types.StringValue("MISSING"),
		Data: types.StringValue("value"),
	}).HasError())

	readResp := resource.ReadResponse{State: state}
	r.Read(t.Context(), resource.ReadRequest{State: state}, &readResp)
	require.False(t, readResp.Diagnostics.HasError(), "%v", readResp.Diagnostics)
	require.True(t, readResp.State.Raw.IsNull())
}

func TestUserActionVariableImport(t *testing.T) {
	t.Parallel()

	client := actionVariableTestClient(t, func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		require.Equal(t, "/api/v1/user/actions/variables/ci_pool", req.URL.Path)
		fmt.Fprint(w, `{"owner_id":1,"name":"CI_POOL","data":"shared"}`)
	})

	r := &userActionVariableResource{client: client}
	importResp := resource.ImportStateResponse{State: actionVariableTestState(t, r)}
	r.ImportState(t.Context(), resource.ImportStateRequest{ID: "ci_pool"}, &importResp)
	require.False(t, importResp.Diagnostics.HasError(), "%v", importResp.Diagnostics)

	var got userActionVariableResourceModel
	require.False(t, importResp.State.Get(t.Context(), &got).HasError())
	require.Equal(t, "ci_pool", got.Name.ValueString())
	require.Equal(t, "shared", got.Data.ValueString())

	for _, bad := range []string{"", "   ", "org/name"} {
		badResp := resource.ImportStateResponse{State: actionVariableTestState(t, r)}
		r.ImportState(t.Context(), resource.ImportStateRequest{ID: bad}, &badResp)
		require.True(t, badResp.Diagnostics.HasError(), bad)
	}
}
