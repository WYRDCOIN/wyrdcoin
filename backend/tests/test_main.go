package tests

import (
	"testing"
)

func TestMain(m *testing.M) {
	// Main test function
	m.Run()
}

func TestBasic(t *testing.T) {
	// Basic test to verify testing infrastructure works
	value := true
	if value != true {
		t.Error("t != true")
	}
	t.Log("Basic test passed!")
}
