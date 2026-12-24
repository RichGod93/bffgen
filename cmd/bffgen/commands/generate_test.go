package commands

import (
	"testing"
)

func TestChiMethod(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{"GET", "GET", "Get"},
		{"POST", "POST", "Post"},
		{"PUT", "PUT", "Put"},
		{"DELETE", "DELETE", "Delete"},
		{"PATCH", "PATCH", "Patch"},
		{"HEAD", "HEAD", "Head"},
		{"OPTIONS", "OPTIONS", "Options"},
		{"lowercase", "get", "Get"},
		{"MixedCase", "GeT", "Get"},
		{"Unknown", "UNKNOWN", "Get"},
		{"Empty", "", "Get"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := chiMethod(tt.input)
			if result != tt.expected {
				t.Errorf("chiMethod(%q) = %q; expected %q", tt.input, result, tt.expected)
			}
		})
	}
}

func TestConvertToEndpointData(t *testing.T) {
	input := []map[string]interface{}{
		{
			"Path":              "/users",
			"Method":            "GET",
			"BackendPath":       "/users",
			"RequiresAuth":      false,
			"HandlerName":       "getUsers",
			"HandlerNamePascal": "GetUsers",
		},
		{
			"Path":              "/users/:id",
			"Method":            "GET",
			"BackendPath":       "/users/:id",
			"RequiresAuth":      true,
			"HandlerName":       "getUserById",
			"HandlerNamePascal": "GetUserById",
		},
	}

	result := convertToEndpointData(input)

	if len(result) != 2 {
		t.Errorf("Expected 2 endpoints, got %d", len(result))
	}

	// Check first endpoint
	if result[0].Path != "/users" {
		t.Errorf("Expected Path='/users', got %q", result[0].Path)
	}
	if result[0].Method != "GET" {
		t.Errorf("Expected Method='GET', got %q", result[0].Method)
	}
	if result[0].RequiresAuth != false {
		t.Errorf("Expected RequiresAuth=false, got %v", result[0].RequiresAuth)
	}

	// Check second endpoint
	if result[1].Path != "/users/:id" {
		t.Errorf("Expected Path='/users/:id', got %q", result[1].Path)
	}
	if result[1].RequiresAuth != true {
		t.Errorf("Expected RequiresAuth=true, got %v", result[1].RequiresAuth)
	}
}

func TestConvertToEndpointDataWithMissingFields(t *testing.T) {
	input := []map[string]interface{}{
		{
			"Path": "/users",
			// Missing other fields
		},
		{}, // Empty map
	}

	result := convertToEndpointData(input)

	// Should handle missing fields gracefully
	if len(result) != 2 {
		t.Errorf("Expected 2 endpoints, got %d", len(result))
	}

	// First should have Path
	if result[0].Path != "/users" {
		t.Errorf("Expected Path='/users', got %q", result[0].Path)
	}

	// Second should be empty but still exist
	if result[1].Path != "" {
		t.Errorf("Expected empty Path, got %q", result[1].Path)
	}
}

func TestConvertToEndpointDataWithWrongTypes(t *testing.T) {
	input := []map[string]interface{}{
		{
			"Path":        123,             // Wrong type
			"Method":      []string{"GET"}, // Wrong type
			"BackendPath": true,            // Wrong type
		},
	}

	result := convertToEndpointData(input)

	// Should handle wrong types gracefully
	if len(result) != 1 {
		t.Errorf("Expected 1 endpoint, got %d", len(result))
	}

	// All fields should be empty due to type mismatch
	if result[0].Path != "" {
		t.Errorf("Expected empty Path, got %q", result[0].Path)
	}
	if result[0].Method != "" {
		t.Errorf("Expected empty Method, got %q", result[0].Method)
	}
}
