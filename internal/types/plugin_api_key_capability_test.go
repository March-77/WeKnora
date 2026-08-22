package types

import "testing"

func TestPluginPlatformCapabilitiesNormalizeAndRemainDistinct(t *testing.T) {
	if got := NormalizeAPIKeyCapability(" SYSTEM_PLUGINS_READ "); got != APIKeyCapabilitySystemPluginsRead {
		t.Fatalf("read capability normalized to %q", got)
	}
	if got := NormalizeAPIKeyCapability("system_plugins_manage"); got != APIKeyCapabilitySystemPluginsManage {
		t.Fatalf("manage capability normalized to %q", got)
	}
	scope := TenantAPIKeyScope{
		ScopeType: APIKeyScopePlatform,
		Capabilities: StringArray{
			string(APIKeyCapabilitySystemPluginsRead), string(APIKeyCapabilitySystemPluginsRead), "unknown",
		},
	}.Normalize()
	if !scope.IsPlatform() || !scope.HasCapability(APIKeyCapabilitySystemPluginsRead) {
		t.Fatalf("normalized scope = %#v", scope)
	}
	if scope.HasCapability(APIKeyCapabilitySystemPluginsManage) {
		t.Fatal("plugin read capability must not imply manage")
	}
}
