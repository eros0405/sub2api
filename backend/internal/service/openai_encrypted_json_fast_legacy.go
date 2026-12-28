//go:build !goexperiment.jsonv2

package service

// Builds with GOEXPERIMENT=nojsonv2 always use the legacy decoder.
func openAIEncryptedJSONUnambiguousFast([]byte) bool { return false }
