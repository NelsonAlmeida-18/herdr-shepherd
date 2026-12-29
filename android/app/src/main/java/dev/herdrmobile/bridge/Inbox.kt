package dev.herdrmobile.bridge

/** Which agents are unread or pinned. See ios/Sources/BridgeKit/Inbox.swift; the two stay in step. */
data class Inbox(
    val unread: Set<String> = emptySet(),
    val pinned: Set<String> = emptySet(),
    val last: Map<String, Status> = emptyMap(),
) {
    fun update(agents: List<Agent>): Inbox {
        val live = agents.map { it.paneId }.toSet()
        val newly = agents.filter { a ->
            val was = last[a.paneId]
            was != null && was != a.status && (a.status == Status.Blocked || a.status == Status.Done)
        }.map { it.paneId }
        return Inbox((unread + newly) intersect live, pinned intersect live, agents.associate { it.paneId to it.status })
    }

    fun markRead(id: String) = copy(unread = unread - id)
    fun togglePin(id: String) = copy(pinned = if (id in pinned) pinned - id else pinned + id)
    fun sorted(agents: List<Agent>) = agents.sortedBy { it.paneId !in pinned } // stable: pinned first, rest keep herdr's order
}
