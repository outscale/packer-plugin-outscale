//go:generate go run -modfile=../../go.mod github.com/hashicorp/packer-plugin-sdk/cmd/packer-sdc struct-markdown
package common

import (
	"context"
	"errors"
	"fmt"

	"github.com/outscale/goutils/sdk/ptr"
	oscgo "github.com/outscale/osc-sdk-go/services/osc/v3"
)

func (d *OmiFilterOptions) GetOwners() []*string {
	res := make([]*string, 0, len(d.Owners))
	for _, owner := range d.Owners {
		i := owner
		res = append(res, &i)
	}
	return res
}

func (d *OmiFilterOptions) GetFilteredImage(
	params oscgo.ReadImagesRequest,
	oscconn *Client,
) (*oscgo.Image, error) {
	ctx := context.Background()

	// We have filters to apply
	if len(d.Filters) > 0 {
		omiFilters := buildOSCOMIFilters(d.Filters)
		// chack if we can parse omi filters
		params.Filters = &omiFilters
	}
	// TODO:Check if AccountIds correspond to Owners.
	if len(d.Owners) > 0 {
		var oid []string
		var oali []string

		for _, o := range d.Owners {
			if isNumeric(o) {
				oid = append(oid, o)
			} else {
				oali = append(oali, o)
			}
		}
		params.Filters.AccountIds = &oid
		params.Filters.AccountAliases = &oali
	}

	imageResp, err := oscconn.ReadImages(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("error querying OMI: %w", err)
	}
	images := ptr.From(imageResp.Images)

	if len(images) == 0 {
		return nil, fmt.Errorf(
			"no OMI was found matching filters: %v",
			ptr.From(params.Filters.ImageNames),
		)
	}

	if len(images) > 1 && !d.MostRecent {
		return nil, errors.New(
			"your query returned more than one result. Please try a more specific search, or set most_recent to true",
		)
	}

	var image oscgo.Image
	if d.MostRecent {
		image = mostRecentOscOmi(images)
	} else {
		image = images[0]
	}
	return &image, nil
}
