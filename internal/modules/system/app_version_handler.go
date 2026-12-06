package system

import (
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

type localizedUpdateText struct {
	Title      string `json:"title"`
	Message    string `json:"message"`
	ButtonText string `json:"button_text"`
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// RegisterAppVersionRoute registers the public /api/v1/app-version endpoint.
func RegisterAppVersionRoute(r *gin.Engine) {
	r.GET("/api/v1/app-version", func(c *gin.Context) {
		minAndroidCode := 23
		if raw := strings.TrimSpace(os.Getenv("MIN_ANDROID_VERSION_CODE")); raw != "" {
			if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
				minAndroidCode = parsed
			}
		}

		minAndroidVer := envOrDefault("MIN_ANDROID_VERSION", "2.0.1")
		latestAndroid := envOrDefault("LATEST_ANDROID_VERSION", "2.0.1")
		minIOS := envOrDefault("MIN_IOS_VERSION", "2.0.1")
		storeURL := envOrDefault("PLAY_STORE_URL", "https://play.google.com/store/apps/details?id=com.aams.manadeeb")

		blockedRaw := envOrDefault("BLOCKED_APP_VERSIONS", "1.0.0,1.0.3,2.0.0")
		var blockedVersions []string
		for _, part := range strings.Split(blockedRaw, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				blockedVersions = append(blockedVersions, trimmed)
			}
		}

		localized := map[string]localizedUpdateText{
			"ar": {
				Title:      envOrDefault("FORCE_UPDATE_TITLE_AR", "تحديث جديد متوفر"),
				Message:    envOrDefault("FORCE_UPDATE_MESSAGE_AR", "يتوفر إصدار جديد ومهم للتطبيق. انقر للتحديث الآن للاستمرار في العمل."),
				ButtonText: envOrDefault("FORCE_UPDATE_BUTTON_AR", "انقر للتحديث"),
			},
			"en": {
				Title:      envOrDefault("FORCE_UPDATE_TITLE_EN", "New Update Available"),
				Message:    envOrDefault("FORCE_UPDATE_MESSAGE_EN", "An important new version is available. Tap to update now to continue."),
				ButtonText: envOrDefault("FORCE_UPDATE_BUTTON_EN", "Tap to Update"),
			},
			"ur": {
				Title:      envOrDefault("FORCE_UPDATE_TITLE_UR", "نیا اپ ڈیٹ دستیاب ہے"),
				Message:    envOrDefault("FORCE_UPDATE_MESSAGE_UR", "ایپ کا نیا اور اہم ورژن دستیاب ہے۔ جاری رکھنے کے لیے ابھی اپ ڈیٹ کرنے پر ٹیپ کریں۔"),
				ButtonText: envOrDefault("FORCE_UPDATE_BUTTON_UR", "اپ ڈیٹ کرنے کے لیے ٹیپ کریں"),
			},
			"bn": {
				Title:      envOrDefault("FORCE_UPDATE_TITLE_BN", "নতুন আপডেট উপলব্ধ"),
				Message:    envOrDefault("FORCE_UPDATE_MESSAGE_BN", "অ্যাপের একটি গুরুত্বপূর্ণ নতুন সংস্করণ উপলব্ধ। চালিয়ে যেতে এখনই আপডেট করতে ট্যাপ করুন।"),
				ButtonText: envOrDefault("FORCE_UPDATE_BUTTON_BN", "আপডেট করতে ট্যাপ করুন"),
			},
		}

		lang := strings.ToLower(strings.TrimSpace(c.Query("lang")))
		selected, ok := localized[lang]
		if !ok {
			selected = localized["ar"]
		}

		c.JSON(http.StatusOK, gin.H{
			"force_update":             true,
			"min_android_version_code": minAndroidCode,
			"min_android_version":      minAndroidVer,
			"latest_android_version":   latestAndroid,
			"min_ios_version":          minIOS,
			"blocked_versions":         blockedVersions,
			"play_store_url":           storeURL,
			"title":                    selected.Title,
			"message":                  selected.Message,
			"button_text":              selected.ButtonText,
			"message_ar":               localized["ar"].Message,
			"message_en":               localized["en"].Message,
			"message_ur":               localized["ur"].Message,
			"message_bn":               localized["bn"].Message,
			"localized":                localized,
		})
	})
}
