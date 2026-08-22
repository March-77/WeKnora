package datasource

import "testing"

func BenchmarkConnectorRegistryGetParallel(b *testing.B) {
	registry := NewConnectorRegistry()
	if err := registry.Register(&registryTestConnector{connectorType: "benchmark"}); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, err := registry.Get("benchmark"); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkConnectorRegistryMetadataSnapshot(b *testing.B) {
	registry := NewConnectorRegistry()
	for index := range 16 {
		connectorType := "benchmark_" + string(rune('a'+index))
		connector := &registryTestConnector{connectorType: connectorType}
		if err := registry.RegisterWithMetadata(connector, ConnectorMetadata{
			Type: connectorType, Name: connectorType, Capabilities: []string{"incremental", "deletion_sync"},
		}); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = registry.ListMetadata()
	}
}
