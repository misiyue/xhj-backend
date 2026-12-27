package utils

const RegisterPasswordRule = "密码必须大于8位，且包含数字和英文字母"

// ValidRegisterPassword 注册密码：长度大于 8，且同时包含数字和英文字母。
func ValidRegisterPassword(password string) bool {
	if len([]rune(password)) <= 8 {
		return false
	}
	var hasDigit, hasLetter bool
	for _, r := range password {
		switch {
		case r >= '0' && r <= '9':
			hasDigit = true
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
			hasLetter = true
		}
		if hasDigit && hasLetter {
			return true
		}
	}
	return false
}
