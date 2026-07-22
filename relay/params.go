package relay

import "encoding/json"

// mergeExtraParams merges an atomic model's configured extra params into a
// marshaled upstream request body. Params are in the upstream API's format
// and win over caller-supplied fields. Any error leaves the body unchanged.
func mergeExtraParams(body []byte, extras map[string]any) []byte {
	if len(extras) == 0 {
		return body
	}
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		return body
	}
	for k, v := range extras {
		m[k] = v
	}
	merged, err := json.Marshal(m)
	if err != nil {
		return body
	}
	return merged
}
