package common

import (
	"github.com/hashicorp/packer-plugin-sdk/multistep"
	"github.com/outscale/goutils/sdk/ptr"
	oscgo "github.com/outscale/osc-sdk-go/services/osc/v3"
)

type BuildInfoTemplate struct {
	BuildRegion   string
	SourceOMI     string
	SourceOMIName string
	SourceOMITags map[string]string
}

func ExtractBuildInfo(region string, state multistep.StateBag) *BuildInfoTemplate {
	rawSourceOMI, hasSourceOMI := state.GetOk("source_image")
	if !hasSourceOMI {
		return &BuildInfoTemplate{
			BuildRegion: region,
		}
	}

	sourceOMI := rawSourceOMI.(oscgo.Image)
	sourceOMITags := make(map[string]string, len(sourceOMI.Tags))
	for _, tag := range sourceOMI.Tags {
		sourceOMITags[tag.Key] = tag.Value
	}

	return &BuildInfoTemplate{
		BuildRegion:   region,
		SourceOMI:     sourceOMI.ImageId,
		SourceOMIName: ptr.From(sourceOMI.ImageName),
		SourceOMITags: sourceOMITags,
	}
}
