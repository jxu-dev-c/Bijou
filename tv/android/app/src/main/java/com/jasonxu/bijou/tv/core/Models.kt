package com.jasonxu.bijou.tv.core

import androidx.annotation.DrawableRes
import com.jasonxu.bijou.tv.R
import kotlinx.serialization.KSerializer
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.encoding.Decoder
import kotlinx.serialization.encoding.Encoder
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonDecoder
import kotlinx.serialization.json.JsonEncoder
import kotlinx.serialization.json.JsonObject

/** One JSON configuration for every boundary with the Go core (verified by ContractJsonTest). */
val CoreJson = Json {
    ignoreUnknownKeys = true
    explicitNulls = false
    coerceInputValues = true
    isLenient = true
    encodeDefaults = true
}

private val EmptyExtra = JsonObject(emptyMap())

@Serializable
enum class Mode(
    val fallbackName: String,
    val fallbackLabel: String,
    val fallbackAccent: Long,
    @DrawableRes val icon: Int,
) {
    @SerialName("bili") BILI("Bilibili", "哔哩哔哩", 0xFFFB7299, R.drawable.mode_bili),
    @SerialName("youtube") YOUTUBE("YouTube", "YouTube", 0xFFFF0033, R.drawable.mode_youtube);

    /** The id used in URL paths, identical to the serial name. */
    val id: String get() = name.lowercase()

    companion object {
        fun fromId(id: String): Mode? = entries.firstOrNull { it.id == id }
    }
}

@Serializable
data class ModeInfo(
    val id: Mode,
    val name: String = id.fallbackName,
    val label: String = id.fallbackLabel,
    val accentColor: String = "",
    val ready: Boolean = true,
    val signedIn: Boolean = false,
    val needsLogin: Boolean = false,
    val needsProxy: Boolean = false,
)

@Serializable
data class ModesResponse(val modes: List<ModeInfo> = emptyList())

@Serializable
enum class Aspect(val ratio: Float) {
    @SerialName("16:9") LANDSCAPE(16f / 9f),
    @SerialName("3:4") PORTRAIT(3f / 4f),
    @SerialName("9:16") VERTICAL(9f / 16f),
}

@Serializable
data class MediaCard(
    val source: Mode,
    val id: String,
    val title: String = "",
    val subtitle: String = "",
    val author: String = "",
    val authorId: String = "",
    val cover: String = "",
    val aspect: Aspect = Aspect.LANDSCAPE,
    val badge: String = "",
    val score: String = "",
    val durationSec: Int = 0,
    val progressSec: Int = 0,
    val episode: Int = 0,
    val totalEpisodes: Int = 0,
    val ref: Long = 0,
    val isLive: Boolean = false,
    val isVertical: Boolean = false,
    /** RFC 3339 or absent: the core reads it as Go `*time.Time`, which rejects "". */
    val watchedAt: String? = null,
    val extra: JsonObject = EmptyExtra,
)

@Serializable
enum class ChannelKind {
    @SerialName("shelves") SHELVES,
    @SerialName("grid") GRID,
    @SerialName("live") LIVE,
    @SerialName("mine") MINE,
}

@Serializable
data class ChannelTab(val id: String, val title: String, val kind: ChannelKind = ChannelKind.SHELVES)

@Serializable
data class ChannelsResponse(val channels: List<ChannelTab> = emptyList())

@Serializable
data class FilterOption(val value: String, val label: String)

@Serializable
data class FilterGroup(val key: String, val label: String, val options: List<FilterOption> = emptyList())

@Serializable
data class Shelf(
    val id: String,
    val title: String,
    val aspect: Aspect = Aspect.LANDSCAPE,
    val items: List<MediaCard> = emptyList(),
    val hasMore: Boolean = false,
    val cursor: String = "",
)

@Serializable
data class FeedPage(
    val hero: MediaCard? = null,
    val shelves: List<Shelf> = emptyList(),
    val items: List<MediaCard> = emptyList(),
    val filters: List<FilterGroup> = emptyList(),
    val nextCursor: String = "",
    val hasMore: Boolean = false,
)

@Serializable
data class Episode(
    val index: Int,
    val id: String = "",
    val title: String = "",
    val ref: Long = 0,
    val durationSec: Int = 0,
    val extra: JsonObject = EmptyExtra,
)

@Serializable
data class Route(val id: String, val name: String = "", val episodes: List<Episode> = emptyList())

/** Reads a card that may be a placeholder `{}` (contract §5 `Detail.card`) as null. */
object OptionalCardSerializer : KSerializer<MediaCard?> {
    override val descriptor = JsonObject.serializer().descriptor
    override fun deserialize(decoder: Decoder): MediaCard? {
        val obj = (decoder as JsonDecoder).decodeJsonElement() as? JsonObject ?: return null
        if ("source" !in obj || "id" !in obj) return null
        return runCatching { decoder.json.decodeFromJsonElement(MediaCard.serializer(), obj) }.getOrNull()
    }
    override fun serialize(encoder: Encoder, value: MediaCard?) {
        val json = (encoder as JsonEncoder).json
        encoder.encodeJsonElement(value?.let { json.encodeToJsonElement(MediaCard.serializer(), it) } ?: JsonObject(emptyMap()))
    }
}

@Serializable
data class Detail(
    @Serializable(with = OptionalCardSerializer::class)
    val card: MediaCard? = null,
    val description: String = "",
    val tags: List<String> = emptyList(),
    val year: String = "",
    val area: String = "",
    val routes: List<Route> = emptyList(),
    val resumeRouteId: String = "",
    val resumeEpisodeIndex: Int = 0,
    val resumePositionSec: Int = 0,
    val related: List<MediaCard> = emptyList(),
    val canCollect: Boolean = false,
    val collected: Boolean = false,
    val canFollow: Boolean = false,
    val followed: Boolean = false,
)

@Serializable
data class PlayRequest(
    val source: Mode,
    val id: String,
    val routeId: String = "",
    val episodeIndex: Int = 0,
    val episodeId: String = "",
    val quality: String = "",
    val extra: JsonObject = EmptyExtra,
)

enum class StreamType { HLS, PROGRESSIVE }

@Serializable
data class QualityOption(val id: String, val label: String = id, val active: Boolean = false)

@Serializable
data class RouteOption(val id: String, val name: String = id, val active: Boolean = false)

@Serializable
enum class SubtitleFormat { @SerialName("vtt") VTT, @SerialName("srt") SRT }

@Serializable
data class SubtitleTrack(
    val id: String,
    val label: String = id,
    val lang: String = "",
    val url: String = "",
    val format: SubtitleFormat = SubtitleFormat.VTT,
    val bilingual: Boolean = false,
)

@Serializable
enum class DanmakuMode { @SerialName("vod") VOD, @SerialName("live") LIVE, @SerialName("none") NONE }

@Serializable
data class DanmakuInfo(
    val supported: Boolean = false,
    val mode: DanmakuMode = DanmakuMode.NONE,
    val endpoint: String = "",
    val wsEndpoint: String = "",
)

@Serializable
data class PlayActions(
    val canLike: Boolean = false,
    val liked: Boolean = false,
    val canCollect: Boolean = false,
    val collected: Boolean = false,
    val canFollow: Boolean = false,
    val followed: Boolean = false,
    val likeCount: Long = 0,
    val commentCount: Long = 0,
)

@Serializable
data class PlaySession(
    val sessionId: String,
    val source: Mode,
    val id: String,
    val title: String = "",
    val subtitle: String = "",
    val author: String = "",
    val cover: String = "",
    val isLive: Boolean = false,
    val isVertical: Boolean = false,
    val aspectRatio: Float = 16f / 9f,
    val streamUrl: String,
    /** The Go core serves both DASH and SABR as HLS on loopback. */
    val streamType: String = "",
    val headers: Map<String, String> = emptyMap(),
    val durationSec: Int = 0,
    val resumePositionSec: Int = 0,
    val qualities: List<QualityOption> = emptyList(),
    val routes: List<RouteOption> = emptyList(),
    val episodes: List<Episode> = emptyList(),
    val currentEpisodeIndex: Int = 0,
    val subtitles: List<SubtitleTrack> = emptyList(),
    val danmaku: DanmakuInfo = DanmakuInfo(),
    val actions: PlayActions = PlayActions(),
) {
    val streamKind: StreamType
        get() = when (streamType.lowercase()) {
            "hls", "m3u8" -> StreamType.HLS
            "progressive", "mp4", "flv" -> StreamType.PROGRESSIVE
            else -> if (streamUrl.substringBefore('?').endsWith(".m3u8", ignoreCase = true)) {
                StreamType.HLS
            } else {
                StreamType.PROGRESSIVE
            }
        }
}

/**
 * Body of `POST /api/v1/play/progress` (internal/core ProgressReport). [card] is what the hub
 * stores for "继续观看": without its title and cover the history row is blank.
 */
@Serializable
data class ProgressReport(
    val sessionId: String,
    val source: Mode,
    val id: String,
    val episodeIndex: Int = 0,
    val ref: Long = 0,
    val positionSec: Int,
    val durationSec: Int,
    val finished: Boolean = false,
    val card: MediaCard,
)

@Serializable
enum class InteractAction {
    @SerialName("like") LIKE,
    @SerialName("collect") COLLECT,
    @SerialName("follow") FOLLOW,
    @SerialName("coin") COIN,
    @SerialName("triple") TRIPLE,
}

@Serializable
data class InteractRequest(
    val source: Mode,
    val id: String,
    val action: InteractAction,
    val on: Boolean = true,
    val authorId: String = "",
    val card: MediaCard? = null,
)

@Serializable
data class Comment(
    val id: String,
    val author: String = "",
    val avatar: String = "",
    val text: String = "",
    val timeText: String = "",
    val likeCount: Long = 0,
    val replyCount: Long = 0,
)

@Serializable
data class CommentPage(val items: List<Comment> = emptyList(), val nextCursor: String = "", val hasMore: Boolean = false)

@Serializable
data class SearchSection(
    val source: Mode,
    val label: String = source.fallbackLabel,
    val items: List<MediaCard> = emptyList(),
    val error: String = "",
)

@Serializable
data class SearchResponse(val sections: List<SearchSection> = emptyList())

@Serializable
data class SuggestResponse(
    val suggestions: List<String> = emptyList(),
    val hot: List<String> = emptyList(),
    val recent: List<String> = emptyList(),
)

/**
 * One danmaku. `mode` and `color` arrive as Bilibili-style numbers (1/4/5, 16777215)
 * or as words/hex strings; the lenient decoder keeps both as text and [DanmakuItem] reads either.
 */
@Serializable
data class DanmakuItem(
    val timeSec: Double = 0.0,
    val text: String,
    val color: String = "",
    val mode: String = "",
    val size: Int = 25,
)

/** The 1-based episode number a card carries (0 = none) as the 0-based index [PlayRequest] wants. */
val MediaCard.episodeIndex: Int get() = (episode - 1).coerceAtLeast(0)

@Serializable
data class DanmakuPage(val items: List<DanmakuItem> = emptyList())

@Serializable
data class HistoryResponse(val items: List<MediaCard> = emptyList())

@Serializable
data class AuthModeStatus(val signedIn: Boolean = false, val account: String = "", val needsLogin: Boolean = false)

@Serializable
data class AuthStatus(val modes: Map<String, AuthModeStatus> = emptyMap())

@Serializable
data class QrStart(
    val sessionId: String,
    val qrUrl: String = "",
    val userCode: String = "",
    val verificationUrl: String = "",
    val expiresInSec: Int = 180,
    val pollIntervalSec: Int = 2,
    val hint: String = "",
)

@Serializable
data class QrPoll(
    val status: String = "waiting",
    val account: String = "",
    val message: String = "",
    val qrUrl: String = "",
    val slowDown: Boolean = false,
) {
    val done: Boolean get() = status == "confirmed" || status == "success" || status == "ok"
    val dead: Boolean get() = status == "expired" || status == "failed" || status == "canceled"
}

/**
 * TV settings (internal/core Settings). `PUT /api/v1/settings` replaces the whole object, so every
 * field the core has must round-trip here, including ones the TV never edits ([theme], [danmakuBlock]).
 */
@Serializable
data class TvSettings(
    val theme: String = "dark",
    @SerialName("oledBlack") val oledPureBlack: Boolean = false,
    val proxyUrl: String = "",
    @SerialName("autoNext") val autoplayNext: Boolean = true,
    @SerialName("danmaku") val danmakuEnabled: Boolean = true,
    val danmakuDensity: Float = 0.6f,
    @SerialName("danmakuSize") val danmakuFontScale: Float = 1.0f,
    val danmakuOpacity: Float = 0.85f,
    val danmakuArea: Float = 0.35f,
    val danmakuBlock: List<String> = emptyList(),
    @SerialName("subtitles") val subtitlesEnabled: Boolean = true,
    @SerialName("subtitleBilingual") val subtitlesBilingual: Boolean = true,
    @SerialName("subtitleSize") val subtitleFontScale: Float = 1.0f,
    val defaultMode: Mode = Mode.BILI,
)

@Serializable
data class Health(
    val ok: Boolean = false,
    val version: String = "",
    val remoteWebUrl: String = "",
    val companionOnline: Boolean = false,
)

/** `GET /api/v1/update`: the newest release and the APK that upgrades this install in place (#304). */
@Serializable
data class TvUpdate(
    val current: String = "",
    val latest: String = "",
    val newer: Boolean = false,
    val notes: String = "",
    /** Empty when the release has no APK this box runs. */
    val asset: String = "",
)

/** `/api/v1/update/download`: [state] is "", "downloading", "ready" (the APK at [path] matched its SHA-256) or "failed". */
@Serializable
data class TvDownload(
    val state: String = "",
    val asset: String = "",
    val done: Long = 0,
    val total: Long = 0,
    val path: String = "",
    val error: String = "",
)

@Serializable
data class CompanionPeer(
    val id: String = "",
    val name: String = "",
    val host: String,
    val port: Int,
    @SerialName("ver") val version: String = "",
)

@Serializable
data class CompanionPeers(val peers: List<CompanionPeer> = emptyList())

@Serializable
data class PairRequest(val host: String, val port: Int, val code: String)

@Serializable
data class PairResult(val paired: Boolean = false, val peerId: String = "", val peerName: String = "")

@Serializable
data class CompanionStatus(
    val paired: Boolean = false,
    val online: Boolean = false,
    val peerId: String = "",
    val peerName: String = "",
    val capabilities: List<String> = emptyList(),
    val lastSyncAt: String = "",
)

@Serializable
data class ProxyUpdate(val proxyUrl: String)

@Serializable
data class ErrorDetail(val code: String = "", val message: String = "", val action: ErrorAction = ErrorAction.NONE)

@Serializable
data class ErrorBody(val error: ErrorDetail = ErrorDetail())

@Serializable
enum class ErrorAction {
    @SerialName("none") NONE,
    @SerialName("login") LOGIN,
    @SerialName("proxy") PROXY,
    @SerialName("companion") COMPANION,
    @SerialName("retry") RETRY,
}

/** `startCore` input (contract §3). */
@Serializable
data class CoreStartConfig(
    val deviceId: String,
    val deviceName: String,
    val appVersion: String,
    val systemProxy: String = "",
    val enableRemoteWeb: Boolean = true,
    val apiPort: Int = 0,
    val remotePort: Int = 0,
)

/** `startCore` output (contract §3). */
@Serializable
data class CoreEndpoint(
    val apiBaseUrl: String = "",
    val mediaBaseUrl: String = "",
    val remoteWebUrl: String = "",
    val token: String = "",
    val error: String = "",
)
