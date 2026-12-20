package dev.herdrmobile.bridge

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter

@Serializable
data class MergeCheck(val name: String, val state: String)

@Serializable
data class MergePr(
    val number: Int,
    val title: String = "",
    val url: String = "",
    val state: String = "",
    val draft: Boolean = false,
    val checks: List<MergeCheck> = emptyList(),
    val checkCounts: Map<String, Int> = emptyMap(),
    /** -1 when the bridge could not ask GitHub. */
    val unresolvedThreads: Int = -1,
    val openTodos: Int = 0,
    val blockers: List<String> = emptyList(),
    val ready: Boolean = false,
) {
    /** `checks` is capped by the bridge, so prefer its totals. */
    private fun count(state: String) = if (checkCounts.isNotEmpty()) checkCounts[state] ?: 0 else checks.count { it.state == state }
    val passing get() = count("pass")
    val failing get() = count("fail")
    val pending get() = count("pending")
}

@Serializable
data class MergeStatus(val pr: MergePr? = null)

enum class Readiness { Ready, Blocked, Unknown }

/** Ready only when nothing blocks and every input is known. */
val MergePr.readiness get() = when {
    blockers.isNotEmpty() -> Readiness.Blocked
    ready && unresolvedThreads >= 0 -> Readiness.Ready
    else -> Readiness.Unknown
}

val MergePr.threadsText get() = if (unresolvedThreads < 0) "unknown" else unresolvedThreads.toString()

val MergePr.checksText get() = when {
    passing + failing + pending == 0 -> "no checks"
    else -> "$passing passing · $failing failing · $pending pending"
}

@Serializable
data class Turn(val n: Int, val started: String = "", val files: Int = 0, val running: Boolean = false)

@Serializable
data class TurnList(val turns: List<Turn> = emptyList())

@Serializable
data class TurnDiff(val n: Int, val diff: String, val truncated: Boolean = false)

@Serializable
data class DispatchTemplate(val name: String, val agent: String = "", val repo: String = "")

@Serializable
data class DispatchTemplates(val available: Boolean = false, val templates: List<DispatchTemplate> = emptyList())

@Serializable
data class DispatchResult(val pane: String, val branch: String = "")

@Serializable
data class AutoApproveStatus(val available: Boolean = false, val enabled: Boolean = false, val until: String? = null, val approved: Int = 0)

@Serializable
data class BluetoothLid(val available: Boolean = false, val enabled: Boolean = false)

/** The Mac's battery guard; [state] is ok | low | waiting | asleep. */
@Serializable
data class BatteryStatus(
    val available: Boolean = false, val percent: Int = 0,
    @SerialName("on_battery") val onBattery: Boolean = false, val threshold: Int = 0, val state: String = "ok",
) {
    val warning get() = when {
        !available || !onBattery || state == "ok" -> null
        state == "low" -> "Mac battery $percent%. It will sleep at $threshold% once agents are idle."
        else -> "Mac battery $percent%. Sleeping as soon as agents finish."
    }
}

@Serializable
data class SettingsReply(
    @SerialName("bluetooth_lid") val bluetoothLid: BluetoothLid = BluetoothLid(),
    val battery: BatteryStatus? = null,
)

@Serializable
data class SessionNote(val id: String, val time: String = "", val text: String, val from: String = "phone")

@Serializable
data class NotesReply(val notes: List<SessionNote> = emptyList())

@Serializable
data class UploadResult(val path: String, val bytes: Long = 0)

/** Local wall-clock time of an RFC 3339 timestamp, or "" when it can't be read. */
fun clockTime(iso: String?, zone: ZoneId = ZoneId.systemDefault()): String =
    runCatching { OffsetDateTime.parse(iso!!).atZoneSameInstant(zone).format(DateTimeFormatter.ofPattern("HH:mm")) }.getOrDefault("")

/** The bridge refuses more paths than this in one /viewed call. */
const val MAX_VIEWED_PATHS = 200
const val MAX_IMAGE_SIDE = 1600
const val MAX_UPLOAD_BYTES = 4_500_000

/** Fits the longest side to [max] and never enlarges. */
fun fitWithin(w: Int, h: Int, max: Int = MAX_IMAGE_SIDE): Pair<Int, Int> {
    val longest = maxOf(w, h)
    if (longest <= max) return w to h
    val f = max.toDouble() / longest
    return maxOf(1, Math.round(w * f).toInt()) to maxOf(1, Math.round(h * f).toInt())
}

/** Largest power-of-two decode subsampling that keeps the longest side at or above [max]. */
fun sampleSize(w: Int, h: Int, max: Int = MAX_IMAGE_SIDE): Int {
    var s = 1
    while (maxOf(w, h) / (s * 2) >= max) s *= 2
    return s
}

fun withImageRef(draft: String, path: String) = (draft.trim() + " Look at this image: $path").trim()
