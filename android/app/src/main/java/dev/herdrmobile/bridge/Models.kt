package dev.herdrmobile.bridge

import kotlinx.serialization.ExperimentalSerializationApi
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonNamingStrategy

@OptIn(ExperimentalSerializationApi::class)
val BridgeJson = Json { ignoreUnknownKeys = true; namingStrategy = JsonNamingStrategy.SnakeCase }

enum class Status(val label: String) {
    Blocked("Needs you"), Working("Working"), Done("Done"), Idle("Idle"), Unknown("Unknown");

    companion object {
        fun parse(s: String?) = entries.firstOrNull { it.name.equals(s, ignoreCase = true) } ?: Unknown
    }
}

@Serializable
data class Agent(
    val paneId: String,
    val agent: String? = null,
    val agentStatus: String = "unknown",
    val displayAgent: String? = null,
    val title: String? = null,
    val cwd: String? = null,
    val workspaceId: String? = null,
) {
    val status get() = Status.parse(agentStatus)
    val displayName get() = displayAgent ?: agent ?: "Agent"
    val folder get() = cwd?.trimEnd('/')?.substringAfterLast('/')?.ifEmpty { null }
}

/** A plain pane (shell, editor). Read-only: the bridge has no input route for it. */
@Serializable
data class Terminal(val paneId: String, val cwd: String? = null, val title: String? = null) {
    val displayName get() = cwd?.trimEnd('/')?.substringAfterLast('/')?.ifEmpty { null } ?: "Terminal"
}

@Serializable
data class Screen(val paneId: String, val text: String, val truncated: Boolean = false, val revision: Long, val prompt: Prompt? = null)

/** The agent's own numbered menu, detected by the bridge. `key` is the digit to send. */
@Serializable
data class Prompt(
    val question: String = "",
    val context: String = "",
    val options: List<PromptOption> = emptyList(),
    val kind: String? = null,
    val command: String? = null,
    val risk: Risk? = null,
)

@Serializable
data class Risk(val level: String, val tags: List<String> = emptyList())

@Serializable
data class PromptOption(val key: String, val label: String)

@Serializable
data class DeviceInfo(val id: String, val scope: String, val self: Boolean = false) {
    /** Both keys of one phone share this name. */
    val name get() = id.removeSuffix("-read").removeSuffix("-write")
}

@Serializable
data class DeviceList(val devices: List<DeviceInfo>)

@Serializable
data class AuditEntry(val time: String? = null, val msg: String = "", val key: String? = null, val method: String? = null, val path: String? = null, val status: Int? = null)

@Serializable
data class AuditList(val entries: List<AuditEntry>)

@Serializable
data class ChangedFile(val path: String, val status: String, val viewed: Boolean = false)

@Serializable
data class Changes(val root: String, val branch: String, val files: List<ChangedFile>, val diff: String, val truncated: Boolean = false)

@Serializable
data class FileContent(val path: String, val size: Long, val kind: String, val text: String? = null, val base64: String? = null)

@Serializable
data class ChatMessage(val i: Int, val role: String, val text: String, val ts: String? = null)

@Serializable
data class Transcript(val agent: String, val total: Int, val hasMore: Boolean, val messages: List<ChatMessage>)

@Serializable
data class AgentList(val agents: List<Agent>)

@Serializable
data class TerminalList(val terminals: List<Terminal>)

enum class DiffKind { Add, Del, Hunk, Context, Meta }

data class DiffLine(val kind: DiffKind, val text: String)

data class FileDiff(val path: String, val lines: List<DiffLine>) {
    val additions get() = lines.count { it.kind == DiffKind.Add }
    val deletions get() = lines.count { it.kind == DiffKind.Del }
}

/** Splits a unified `git diff` into per-file sections. */
fun parseDiff(text: String): List<FileDiff> {
    val out = mutableListOf<FileDiff>()
    var path: String? = null
    var lines = mutableListOf<DiffLine>()
    var inHunk = false
    fun flush() { path?.let { out += FileDiff(it, lines) } }
    for (l in text.split("\n")) {
        when {
            l.startsWith("diff --git ") -> { flush(); lines = mutableListOf(); inHunk = false; path = l.substringAfterLast(" b/") }
            l.startsWith("@@") -> { inHunk = true; lines += DiffLine(DiffKind.Hunk, l) }
            inHunk && l.startsWith("+") -> lines += DiffLine(DiffKind.Add, l)
            inHunk && l.startsWith("-") -> lines += DiffLine(DiffKind.Del, l)
            inHunk -> lines += DiffLine(DiffKind.Context, l)
            path != null && l.isNotEmpty() -> lines += DiffLine(DiffKind.Meta, l)
        }
    }
    flush()
    return out
}

/** The last [n] non-empty trimmed lines: what a blocked agent is asking. */
fun String.tail(n: Int) = lineSequence().map { it.trim() }.filter { it.isNotEmpty() }.toList().takeLast(n).joinToString("\n")

class BridgeException(val kind: Kind, message: String) : Exception(message) {
    enum class Kind { Unauthorized, Forbidden, StaleScreen, RateLimited, NotAnAgent, AgentBlocked, Server, Offline, InsecureUrl, PairingRejected, AlreadyPaired, Cancelled }

    companion object {
        fun map(code: Int, name: String): BridgeException = when {
            code == 403 && (name == "blocked_file" || name == "outside_repo") ->
                BridgeException(Kind.Server, "This file can't be shown (credentials or outside the repo).")
            code == 403 && name == "autoapprove_disabled" -> BridgeException(Kind.Forbidden, "Auto-approve is turned off on your computer.")
            code == 403 && name == "dispatch_disabled" -> BridgeException(Kind.Forbidden, "Starting agents from the phone is turned off on your computer.")
            code == 404 && name == "unknown_template" -> BridgeException(Kind.Server, "That template no longer exists. Close this and try again.")
            code == 429 && name == "dispatch_limit" -> BridgeException(Kind.RateLimited, "Too many agents started this hour. Try again later.")
            code == 415 && name == "not_an_image" -> BridgeException(Kind.Server, "That file isn't a supported image (png, jpg, gif or webp).")
            code == 401 -> BridgeException(Kind.Unauthorized, "The bridge rejected this device. Re-pair it on your computer.")
            code == 403 -> BridgeException(Kind.Forbidden, "This device has read-only access.")
            code == 429 -> BridgeException(Kind.RateLimited, "Too many requests. Wait a moment.")
            name == "stale_screen" -> BridgeException(Kind.StaleScreen, "The screen changed. Review it and try again.")
            name == "agent_blocked" -> BridgeException(Kind.AgentBlocked, "The agent is waiting on a prompt. Answer it with the key buttons.")
            code == 404 && (name == "no_such_agent" || name == "no_such_terminal") -> BridgeException(Kind.NotAnAgent, "That pane is no longer running an agent.")
            code == 404 && name == "no_transcript" -> BridgeException(Kind.Server, "The chat history isn't available for this agent yet (only Claude and Copilot sessions are supported).")
            code == 404 && name == "no_repo" -> BridgeException(Kind.Server, "This agent's folder is not a git repository.")
            code == 413 && name == "too_large" -> BridgeException(Kind.Server, "This file is too large to preview.")
            else -> BridgeException(Kind.Server, "Bridge error: " + name.ifEmpty { "HTTP $code" })
        }
    }
}
