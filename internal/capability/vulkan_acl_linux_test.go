package capability

import (
	"encoding/hex"
	"testing"
)

func TestACLGroupAccessRequiresAnActualGrant(t *testing.T) {
	// Linux ACL with a named-user read/write grant, owning group initially
	// denied and a read/write mask reflected in stat's group permission bits.
	acl, err := hex.DecodeString("0200000001000600ffffffff02000600e803000004000000ffffffff10000600ffffffff20000000ffffffff")
	if err != nil {
		t.Fatal(err)
	}
	if aclGrantsRenderGroup(acl, 109, []int{109}) {
		t.Fatal("owning group inherited the named user's access through the mask")
	}
	acl[22] = 6 // owning group permissions
	if !aclGrantsRenderGroup(acl, 109, []int{109}) {
		t.Fatal("owning group read/write grant was not recognized")
	}
	if aclGrantsRenderGroup(acl, 109, []int{1000}) {
		t.Fatal("provider user ACL was treated as a group grant")
	}
	if !aclGrantsRenderUser(acl, 1000, 109, 1000) {
		t.Fatal("named user grant did not authorize UID mapping")
	}
	if aclGrantsRenderUser(acl, 1001, 109, 1001) {
		t.Fatal("supplementary group grant was treated as a primary group grant")
	}
}
