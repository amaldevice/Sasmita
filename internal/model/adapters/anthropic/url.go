package anthropic

import "github.com/amaldevice/sasmita/internal/model"

// endpointURL joins a configured base URL with an Anthropic-compatible path; see
// model.EndpointURL for how versioned and bare base URLs resolve.
func endpointURL(base, suffix string) string {
	return model.EndpointURL(base, suffix)
}
