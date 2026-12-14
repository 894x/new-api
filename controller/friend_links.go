package controller

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	_ "golang.org/x/image/webp"
)

type friendLink struct {
	URL     string `json:"url"`
	Tooltip string `json:"tooltip"`
	IconURL string `json:"icon_url"`
}

type friendLinkSet struct {
	links []friendLink
	icons map[string][]byte
}

func validFriendURL(value string, imageURL bool) bool {
	if utf8.RuneCountInString(value) > 2048 || strings.Contains(value, "\\") ||
		strings.IndexFunc(value, unicode.IsSpace) >= 0 || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return false
	}
	u, err := url.Parse(value)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && (imageURL || u.Scheme != "http")) {
		return false
	}
	if port := u.Port(); port != "" {
		_, err = strconv.ParseUint(port, 10, 16)
	}
	return err == nil
}

func decodeFriendIcon(source string) ([]byte, error) {
	const maxBytes = 256 << 10
	invalid := errors.New("请上传 PNG、JPEG 或 WebP 图标，最大 256 KB，单边不超过 1024 像素")
	prefix, encoded, ok := strings.Cut(source, ",")
	if !ok || len(encoded) > base64.StdEncoding.EncodedLen(maxBytes) {
		return nil, invalid
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(data) > maxBytes {
		return nil, invalid
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "png" && format != "jpeg" && format != "webp") ||
		prefix != "data:image/"+format+";base64" || config.Width > 1024 || config.Height > 1024 {
		return nil, invalid
	}
	if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
		return nil, invalid
	}
	return data, nil
}

func parseFriendLinks(raw string) (friendLinkSet, error) {
	var links []friendLink
	if len(raw) > 5<<20 || common.UnmarshalJsonStr(raw, &links) != nil || links == nil || len(links) > 12 {
		return friendLinkSet{}, errors.New("友链配置应为数组，最多添加 12 条友链")
	}
	icons := make(map[string][]byte)
	for i := range links {
		link := &links[i]
		link.URL = strings.TrimSpace(link.URL)
		link.Tooltip = strings.TrimSpace(link.Tooltip)
		link.IconURL = strings.TrimSpace(link.IconURL)
		if !validFriendURL(link.URL, false) {
			return friendLinkSet{}, fmt.Errorf("第 %d 条友链需填写有效的 HTTP 或 HTTPS 地址", i+1)
		}
		if link.Tooltip == "" || utf8.RuneCountInString(link.Tooltip) > 80 || strings.IndexFunc(link.Tooltip, unicode.IsControl) >= 0 {
			return friendLinkSet{}, fmt.Errorf("第 %d 条友链的提示文字需为 1–80 个字符，不能包含控制字符", i+1)
		}
		if strings.HasPrefix(link.IconURL, "data:") {
			data, err := decodeFriendIcon(link.IconURL)
			if err != nil {
				return friendLinkSet{}, fmt.Errorf("第 %d 条友链：%w", i+1, err)
			}
			hash := fmt.Sprintf("%x", sha256.Sum256(data))
			icons[hash] = data
			link.IconURL = "/api/friend-icons/" + hash
		} else if !validFriendURL(link.IconURL, true) {
			return friendLinkSet{}, fmt.Errorf("第 %d 条友链请上传图标或填写 HTTPS 图片地址", i+1)
		}
	}
	return friendLinkSet{links: links, icons: icons}, nil
}

// Keep only the current immutable snapshot. Uploaded images stay out of /api/status.
var friendLinkCache struct {
	sync.Mutex
	raw string
	set friendLinkSet
}

func currentFriendLinks(raw string) friendLinkSet {
	friendLinkCache.Lock()
	defer friendLinkCache.Unlock()
	if raw != friendLinkCache.raw {
		set, _ := parseFriendLinks(raw)
		friendLinkCache.raw = raw
		friendLinkCache.set = set
	}
	return friendLinkCache.set
}

func GetFriendIcon(c *gin.Context) {
	common.OptionMapRWMutex.RLock()
	set := currentFriendLinks(common.OptionMap["FriendLinks"])
	common.OptionMapRWMutex.RUnlock()
	data, ok := set.icons[c.Param("hash")]
	if !ok {
		c.Status(http.StatusNotFound)
		return
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", "public, max-age=31536000, immutable")
	c.Data(http.StatusOK, http.DetectContentType(data), data)
}
