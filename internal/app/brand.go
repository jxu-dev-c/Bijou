package app

// brandName is the unified user-facing application name for the macOS-native
// Bijou desktop experience.
const brandName = "Bijou"

// sourceLabel is the platform name shared by navigation, settings and media cards.
func sourceLabel(m appMode) string {
	switch m {
	case modeHongguo:
		return "红果短剧"
	case modeTikTok:
		return "TikTok"
	case modeBili:
		return "哔哩哔哩"
	case modeYouTube:
		return "YouTube"
	case modeRenren:
		return "人人视频"
	case modeTVBox:
		return "影视"
	case modeFanqie:
		return "番茄小说"
	}
	return "抖音"
}
