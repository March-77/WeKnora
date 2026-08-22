package main

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBundledFixturesPassProductionEvaluator(t *testing.T) {
	fixtureDir := filepath.Join("..", "..", "benchmarks", "learning-graph", "fixtures")
	result, failures, err := run(fixtureDir, true)
	require.NoError(t, err)
	require.Empty(t, failures)
	require.True(t, result.SyntheticFixture)
	require.Equal(t, schemaVersion, result.SchemaVersion)
	require.NotEmpty(t, result.FixtureSHA256)
	require.Equal(t, 0, result.Metrics["failure_count"])
}
