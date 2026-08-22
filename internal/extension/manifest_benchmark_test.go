package extension

import "testing"

func BenchmarkParseAndValidateManifest(b *testing.B) {
	data := []byte(validManifestYAML)
	opts := ManifestValidationOptions{WeKnoraVersion: "0.7.2"}
	b.ReportAllocs()
	for b.Loop() {
		if _, _, err := ParseAndValidateManifest(data, opts); err != nil {
			b.Fatal(err)
		}
	}
}
