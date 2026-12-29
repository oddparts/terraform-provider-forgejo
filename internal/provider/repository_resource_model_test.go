package provider

import (
	"testing"

	"codeberg.org/mvdkleijn/forgejo-sdk/forgejo/v3"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/require"
)

func TestRepositoryModelRefreshesEditableSettings(t *testing.T) {
	repository := &forgejo.Repository{
		DefaultDeleteBranchAfterMerge: true,
		AllowFastForwardOnly:          true,
		AllowRebaseUpdate:             false,
		DefaultAllowMaintainerEdit:    true,
		DefaultUpdateStyle:            "rebase",
		GloballyEditableWiki:          true,
		WikiBranch:                    "wiki",
	}

	var model repositoryResourceModel
	model.from(repository)

	require.True(t, model.DefaultDeleteBranchAfterMerge.ValueBool())
	require.True(t, model.AllowFastForwardOnly.ValueBool())
	require.False(t, model.AllowRebaseUpdate.ValueBool())
	require.True(t, model.DefaultAllowMaintainerEdit.ValueBool())
	require.Equal(t, "rebase", model.DefaultUpdateStyle.ValueString())
	require.True(t, model.GloballyEditableWiki.ValueBool())
	require.Equal(t, "wiki", model.WikiBranch.ValueString())
}

// Forgejo 17 leaves these three out of the repository it returns.
func TestRepositoryModelKeepsSettingsForgejoDoesNotReturn(t *testing.T) {
	model := repositoryResourceModel{
		AllowManualMerge:      types.BoolValue(true),
		AutodetectManualMerge: types.BoolUnknown(),
		EnablePrune:           types.BoolUnknown(),
	}

	var opts forgejo.EditRepoOption
	model.to(&opts)
	require.True(t, *opts.AllowManualMerge)
	require.Nil(t, opts.AutodetectManualMerge)
	require.Nil(t, opts.EnablePrune)

	model.from(&forgejo.Repository{})
	require.True(t, model.AllowManualMerge.ValueBool())
	// Not false, or setting false later would look like no change.
	require.True(t, model.AutodetectManualMerge.IsNull())
	require.True(t, model.EnablePrune.IsNull())
}
