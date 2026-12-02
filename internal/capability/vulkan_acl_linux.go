package capability

import (
	"encoding/binary"
	"errors"
	"io/fs"
	"os"
	"slices"
	"syscall"
)

const renderACLAttribute = "system.posix_acl_access"

func vulkanDeviceAccess(device string, info fs.FileInfo, groups []int) VulkanDeviceAccess {
	mode := info.Mode().Perm()
	if mode&0o006 == 0o006 {
		return VulkanPublicAccess
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0
	}
	acl, err := readRenderACL(device)
	if err != nil {
		return 0
	}
	owningGroup := int(stat.Gid)
	groupMaskAllowsRW := mode&0o060 == 0o060
	var access VulkanDeviceAccess
	if groupMaskAllowsRW && aclGrantsRenderGroup(acl, owningGroup, groups) {
		access |= VulkanGroupAccess
	}
	effectiveUID := os.Geteuid()
	switch {
	case effectiveUID == int(stat.Uid):
		if mode&0o600 == 0o600 {
			access |= VulkanProviderAccess
		}
	case groupMaskAllowsRW:
		if aclGrantsRenderUser(acl, effectiveUID, owningGroup, os.Getegid()) {
			access |= VulkanProviderAccess
		}
	}
	return access
}

func readRenderACL(device string) ([]byte, error) {
	size, err := syscall.Getxattr(device, renderACLAttribute, nil)
	if errors.Is(err, syscall.ENODATA) || errors.Is(err, syscall.ENOTSUP) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	acl := make([]byte, size)
	n, err := syscall.Getxattr(device, renderACLAttribute, acl)
	if err != nil {
		return nil, err
	}
	return acl[:n], nil
}

const (
	aclHeaderSize     = 4
	aclEntrySize      = 8
	aclVersion        = 2
	aclUserTag        = 0x02
	aclOwningGroupTag = 0x04
	aclNamedGroupTag  = 0x08
	aclReadWrite      = 0x06
)

func validACLEntries(acl []byte) []byte {
	if len(acl) < aclHeaderSize || (len(acl)-aclHeaderSize)%aclEntrySize != 0 ||
		binary.LittleEndian.Uint32(acl) != aclVersion {
		return nil
	}
	return acl[aclHeaderSize:]
}

// The caller has checked the group mode bits, which are the ACL mask when
// present. The owning-group or a matching named-group entry must also grant
// both permissions. Layout and tags come from Linux's posix_acl_xattr.h and
// posix_acl.h UAPI headers.
func aclGrantsRenderGroup(acl []byte, owningGroup int, groups []int) bool {
	if acl == nil {
		return slices.Contains(groups, owningGroup)
	}
	for entry := validACLEntries(acl); len(entry) >= aclEntrySize; entry = entry[aclEntrySize:] {
		if binary.LittleEndian.Uint16(entry[2:])&aclReadWrite != aclReadWrite {
			continue
		}
		switch binary.LittleEndian.Uint16(entry) {
		case aclOwningGroupTag:
			if slices.Contains(groups, owningGroup) {
				return true
			}
		case aclNamedGroupTag:
			if slices.Contains(groups, int(binary.LittleEndian.Uint32(entry[4:]))) {
				return true
			}
		}
	}
	return false
}

// The mapped provider identity retains its UID and primary GID. A named
// user entry takes precedence over grants through the primary group.
func aclGrantsRenderUser(acl []byte, uid int, owningGroup int, primaryGroup int) bool {
	for entry := validACLEntries(acl); len(entry) >= aclEntrySize; entry = entry[aclEntrySize:] {
		if binary.LittleEndian.Uint16(entry) == aclUserTag && int(binary.LittleEndian.Uint32(entry[4:])) == uid {
			return binary.LittleEndian.Uint16(entry[2:])&aclReadWrite == aclReadWrite
		}
	}
	return aclGrantsRenderGroup(acl, owningGroup, []int{primaryGroup})
}
