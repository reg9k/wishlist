package usecase

import (
	"fmt"
	"github.com/grulex/go-wishlist/pkg/file"
	"net/http"
)

func GetFileUrl(r *http.Request, link file.Link) string {
	if link.StorageType == file.StorageTypeRemoteLink {
		return string(link.ID)
	}
	return fmt.Sprintf("/api/images/%s", link.Base64())
}
