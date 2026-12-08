package common

import (
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/hashicorp/packer-plugin-sdk/template/config"
	"github.com/hashicorp/packer-plugin-sdk/template/interpolate"
	"github.com/outscale/osc-sdk-go/services/osc/v3"
	"github.com/outscale/osc-sdk-go/v3/pkg/options"
	"github.com/outscale/osc-sdk-go/v3/pkg/profile"
)

// AccessConfig is for common configuration related to Outscale API access
type AccessConfig struct {
	AccessKey             string         `mapstructure:"access_key"`
	CustomEndpointOAPI    string         `mapstructure:"custom_endpoint_oapi"`
	InsecureSkipTLSVerify config.Trilean `mapstructure:"insecure_skip_tls_verify"`
	MFACode               string         `mapstructure:"mfa_code"`
	ProfileName           string         `mapstructure:"profile"`
	RawRegion             string         `mapstructure:"region"`
	SecretKey             string         `mapstructure:"secret_key"`
	SkipMetadataApiCheck  bool           `mapstructure:"skip_metadata_api_check"`
	Token                 string         `mapstructure:"token"`
	X509certPath          string         `mapstructure:"x509_cert_path"`
	X509keyPath           string         `mapstructure:"x509_key_path"`
	Sanitize              config.Trilean `mapstructure:"sanitize"`
}

type Client struct {
	*osc.Client
}

func (c *AccessConfig) GetRegion() string {
	return c.RawRegion
}

func (c *AccessConfig) NewProfile() (*profile.Profile, error) {
	opts := profile.Options{
		Overrides: profile.Fields{
			AccessKey:      c.AccessKey,
			SecretKey:      c.SecretKey,
			Region:         c.RawRegion,
			TlsSkipVerify:  c.InsecureSkipTLSVerify.ToBoolPointer(),
			X509ClientCert: c.X509certPath,
			X509ClientKey:  c.X509keyPath,
			Endpoints:      map[profile.OscService]string{profile.OscServiceApi: c.CustomEndpointOAPI},
		},
	}
	if c.ProfileName != "" {
		opts.ProfileName = &c.ProfileName
	}

	configure := func(target *profile.Options) error {
		*target = opts
		return nil
	}

	var explanation profile.Explanation
	sdkProfile, err := profile.NewWith(configure, profile.ExplainTo(&explanation))
	if err != nil {
		return nil, err
	}

	var message strings.Builder
	fmt.Fprintf(&message, "\nProfile explanation for %s client:\n", profile.OscServiceApi)

	table := tabwriter.NewWriter(&message, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "\t\tFIELD\tSOURCE") //nolint:errcheck
	for _, field := range slices.Sorted(maps.Keys(explanation.Sources)) {
		fmt.Fprintf(table, "\t\t%s\t%s\n", field, explanation.Sources[field]) //nolint:errcheck
	}
	_ = table.Flush()

	fmt.Fprintf(&message, "Profile name:\t%q\n", sdkProfile.Name)
	if explanation.File != nil {
		fmt.Fprintf(&message, "Config file:\t%q\n", *explanation.File)
	}
	log.Print(message.String())

	return sdkProfile, nil
}

func (c *AccessConfig) NewOSCClient() (*Client, error) {
	profile, err := c.NewProfile()
	if err != nil {
		return nil, fmt.Errorf("new profile: %w", err)
	}

	client, err := osc.NewClient(profile, options.WithLogging(newLogger(c.Sanitize.True())))
	if err != nil {
		return nil, fmt.Errorf("new client: %w", err)
	}

	return &Client{
		Client: client,
	}, nil
}

func (c *AccessConfig) Prepare(ctx *interpolate.Context) []error {
	var errs []error

	useDeprecatedEnv := func(deprecatedVar, replacementVar string) {
		if os.Getenv(replacementVar) != "" {
			return
		}
		value := os.Getenv(deprecatedVar)
		if value == "" {
			return
		}

		err := os.Setenv(replacementVar, value)
		if err != nil {
			errs = append(errs, err)
		}
		log.Printf("%s environment variable is deprecated and support will be dropped in the next major version, use the %s environment variable instead", deprecatedVar, replacementVar)
	}

	useDeprecatedEnv("OUTSCALE_ACCESSKEYID", "OSC_ACCESS_KEY")
	useDeprecatedEnv("OUTSCALE_SECRETKEYID", "OSC_SECRET_KEY")
	useDeprecatedEnv("OUTSCALE_REGION", "OSC_REGION")
	useDeprecatedEnv("OUTSCALE_X509CERT", "OSC_X509_CLIENT_CERT")
	useDeprecatedEnv("OUTSCALE_X509KEY", "OSC_X509_CLIENT_KEY")
	useDeprecatedEnv("OUTSCALE_OAPI_URL", "OSC_ENDPOINT_API")

	if c.SkipMetadataApiCheck {
		log.Println("(WARN) skip_metadata_api_check ignored.")
	}
	// Either both access and secret key must be set or neither of them should
	// be.
	if (len(c.AccessKey) > 0) != (len(c.SecretKey) > 0) {
		errs = append(errs,
			errors.New("`access_key` and `secret_key` must both be either set or not set. "))
	}

	if c.Sanitize == config.TriUnset {
		c.Sanitize = config.TriTrue
	}

	return errs
}
