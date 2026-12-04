package containerengine

// CapDropAll and NoNewPrivileges are the Podman create flags that drop kernel
// capabilities and block privilege escalation for every workload.
// defaultUserNamespace is empty so Podman's rootless default mapping is used.
// --userns=nomap fails to start containers on Podman 4.9.3 (cgroup2 mount is denied).
const (
	defaultUserNamespace = ""
	CapDropAll           = "--cap-drop=ALL"
	NoNewPrivileges      = "--security-opt=no-new-privileges"
)

// RequiredPrivilegeDropFlags are the privilege-dropping flags that must appear
// on every podman create. The live dashboard privilege_dropping probe checks
// these against BaseIsolationFlags.
func RequiredPrivilegeDropFlags() []string {
	return []string{CapDropAll, NoNewPrivileges}
}

// BaseIsolationFlags are the fixed create flags applied to every workload
// before resource limits, volumes, and the image reference.
func BaseIsolationFlags() []string {
	return baseIsolationFlags(defaultUserNamespace)
}

func baseIsolationFlags(userNamespace string) []string {
	var flags []string
	if userNamespace != "" {
		flags = append(flags, "--userns="+userNamespace)
	}
	return append(flags,
		"--user=65534:65534",
		CapDropAll, NoNewPrivileges, "--network=none",
		"--pid=private", "--ipc=private", "--uts=private",
		"--read-only", "--read-only-tmpfs=false", "--image-volume=ignore",
		"--tmpfs=/tmp:rw,noexec,nosuid,nodev,size=64m,mode=1777",
	)
}
