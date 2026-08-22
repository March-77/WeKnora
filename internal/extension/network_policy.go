package extension

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const defaultEgressProxyPort = 3128

// DockerAllowlistProvisioner creates a per-instance internal Docker network.
// The plugin joins only that network, while a trusted proxy joins both the
// internal network and an egress-capable network. Consequently raw sockets in
// the plugin cannot route around the HTTP(S) allowlist proxy.
type DockerAllowlistProvisioner struct {
	binary      string
	proxyImage  string
	executor    CommandExecutor
	stopTimeout time.Duration
}

type DockerAllowlistProvisionerConfig struct {
	Binary      string
	ProxyImage  string
	Executor    CommandExecutor
	StopTimeout time.Duration
}

func NewDockerAllowlistProvisioner(cfg DockerAllowlistProvisionerConfig) (*DockerAllowlistProvisioner, error) {
	binary := strings.TrimSpace(cfg.Binary)
	if binary == "" {
		binary = "docker"
	}
	image := strings.TrimSpace(cfg.ProxyImage)
	if image == "" {
		return nil, ErrAllowlistUnavailable
	}
	if strings.ContainsAny(image, "\r\n\x00") {
		return nil, errors.New("egress proxy image contains invalid characters")
	}
	executor := cfg.Executor
	if executor == nil {
		executor = OSCommandExecutor{}
	}
	stopTimeout := cfg.StopTimeout
	if stopTimeout <= 0 {
		stopTimeout = 10 * time.Second
	}
	return &DockerAllowlistProvisioner{
		binary: binary, proxyImage: image, executor: executor, stopTimeout: stopTimeout,
	}, nil
}

func (p *DockerAllowlistProvisioner) Prepare(ctx context.Context, instanceID string, hosts []string) (*NetworkAttachment, error) {
	segment := safeRuntimeSegment(instanceID)
	networkName := "weknora-plugin-net-" + segment
	proxyName := "weknora-plugin-proxy-" + segment
	allowlist := strings.Join(hosts, ",")
	if segment == "unknown" || allowlist == "" {
		return nil, errors.New("instance id and at least one allowlisted host are required")
	}

	if _, err := p.executor.Run(ctx, p.binary,
		"network", "create", "--internal",
		"--label", "io.weknora.knoraplug=true",
		"--label", "io.weknora.plugin.instance="+instanceID,
		networkName,
	); err != nil {
		return nil, fmt.Errorf("create plugin internal network: %w", err)
	}
	cleanupNetwork := func(cleanupCtx context.Context) error {
		_, err := p.executor.Run(cleanupCtx, p.binary, "network", "rm", networkName)
		return err
	}

	proxyArgs := []string{
		"run", "--detach", "--name", proxyName,
		"--label", "io.weknora.knoraplug=true",
		"--label", "io.weknora.plugin.instance=" + instanceID,
		"--label", "io.weknora.plugin.component=egress-proxy",
		"--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges:true",
		"--user", "65532:65532", "--pids-limit", "64", "--memory", "67108864", "--cpus", "0.25",
		"--network", "bridge",
		"--env", "WEKNORA_EGRESS_LISTEN=:" + strconv.Itoa(defaultEgressProxyPort),
		"--env", "WEKNORA_EGRESS_ALLOWLIST=" + allowlist,
		p.proxyImage,
	}
	output, err := p.executor.Run(ctx, p.binary, proxyArgs...)
	if err != nil {
		_ = cleanupNetwork(context.Background())
		return nil, fmt.Errorf("start trusted egress proxy: %w", err)
	}
	proxyRef := strings.TrimSpace(string(output))
	if proxyRef == "" {
		_ = cleanupNetwork(context.Background())
		return nil, errors.New("docker returned an empty egress proxy container id")
	}
	cleanupProxy := func(cleanupCtx context.Context) error {
		timeout := strconv.Itoa(max(1, int(p.stopTimeout.Seconds())))
		_, stopErr := p.executor.Run(cleanupCtx, p.binary, "stop", "--time", timeout, proxyRef)
		_, removeErr := p.executor.Run(cleanupCtx, p.binary, "rm", "--force", proxyRef)
		return errors.Join(stopErr, removeErr)
	}

	if _, err := p.executor.Run(ctx, p.binary, "network", "connect", "--alias", "egress-proxy", networkName, proxyRef); err != nil {
		_ = cleanupProxy(context.Background())
		_ = cleanupNetwork(context.Background())
		return nil, fmt.Errorf("attach trusted egress proxy: %w", err)
	}

	proxyURL := "http://egress-proxy:" + strconv.Itoa(defaultEgressProxyPort)
	return &NetworkAttachment{
		DockerArgs: []string{"--network", networkName},
		Env: map[string]string{
			"HTTP_PROXY": proxyURL, "HTTPS_PROXY": proxyURL,
			"http_proxy": proxyURL, "https_proxy": proxyURL,
			"NO_PROXY": "", "no_proxy": "",
		},
		Cleanup: func(cleanupCtx context.Context) error {
			return errors.Join(cleanupProxy(cleanupCtx), cleanupNetwork(cleanupCtx))
		},
	}, nil
}
