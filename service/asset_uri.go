package service

import (
	"errors"
	"strings"
)

func RejectAssetReferences(payload any) error {
	if containsAssetURI(payload) {
		return errors.New("asset:// references are not supported")
	}
	return nil
}

func containsAssetURI(value any) bool {
	switch typed := value.(type) {
	case map[string]any:
		for _, child := range typed {
			if containsAssetURI(child) {
				return true
			}
		}
	case []any:
		for _, child := range typed {
			if containsAssetURI(child) {
				return true
			}
		}
	case string:
		value := strings.TrimSpace(typed)
		return len(value) >= len("asset://") && strings.EqualFold(value[:len("asset://")], "asset://")
	}
	return false
}
