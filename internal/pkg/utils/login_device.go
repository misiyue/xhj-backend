package utils

import "strings"

const loginDeviceMaxLen = 32

// NormalizeLoginDevice 把客户端 platform / User-Agent 归一成 pc、iphone、android、web。
func NormalizeLoginDevice(platform, userAgent string) string {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "pc", "desktop", "windows", "mac", "macos", "linux":
		return "pc"
	case "iphone", "ios", "apple", "ipad":
		return "iphone"
	case "android":
		return "android"
	case "web", "h5", "browser":
		return "web"
	}

	ua := strings.ToLower(userAgent)
	switch {
	case strings.Contains(ua, "iphone"), strings.Contains(ua, "ipad"), strings.Contains(ua, "ios"):
		return "iphone"
	case strings.Contains(ua, "android"):
		return "android"
	case strings.Contains(ua, "windows"), strings.Contains(ua, "macintosh"), strings.Contains(ua, "linux"):
		return "web"
	}

	raw := strings.ToLower(strings.TrimSpace(platform))
	if len(raw) > loginDeviceMaxLen {
		return raw[:loginDeviceMaxLen]
	}
	return raw
}

// ClipLoginIP 按 users.login_ip / register_ip 的 varchar(32) 截断。
func ClipLoginIP(ip string) string {
	ip = strings.TrimSpace(ip)
	if len(ip) > 32 {
		return ip[:32]
	}
	return ip
}
