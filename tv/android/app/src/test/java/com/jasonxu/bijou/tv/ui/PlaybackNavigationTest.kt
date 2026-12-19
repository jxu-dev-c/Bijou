package com.jasonxu.bijou.tv.ui

import com.jasonxu.bijou.tv.core.MediaCard
import com.jasonxu.bijou.tv.core.Mode
import com.jasonxu.bijou.tv.core.ModeInfo
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class PlaybackNavigationTest {
    @Test
    fun startupRestoresTheLastAvailablePlatformOrUsesTheDefault() {
        val available = listOf(ModeInfo(Mode.BILI), ModeInfo(Mode.YOUTUBE, ready = false))

        assertEquals(Mode.YOUTUBE, startupMode("youtube", Mode.BILI, available))
        assertEquals(Mode.BILI, startupMode(null, Mode.BILI, available))
        assertEquals(Mode.BILI, startupMode("unknown", Mode.BILI, available))
        assertEquals(Mode.YOUTUBE, startupMode("unknown", Mode.BILI, listOf(ModeInfo(Mode.YOUTUBE))))
        assertEquals(Mode.BILI, startupMode("unknown", Mode.YOUTUBE, emptyList()))
    }

    @Test
    fun longVideoQueueStepsInFeedOrderAndSkipsLiveCardsOnTheNextPage() {
        val first = MediaCard(Mode.YOUTUBE, "first")
        val second = MediaCard(Mode.YOUTUBE, "second")
        val live = MediaCard(Mode.YOUTUBE, "live", isLive = true)
        val third = MediaCard(Mode.YOUTUBE, "third")
        val queue = PlaybackQueue(listOf(first, second), 1, "youtube/home").append(listOf(live, third))

        assertEquals(first, queue.step(-1)?.current)
        val next = queue.step(1)
        assertEquals(third, next?.current)
        assertNull(next?.step(1))
    }
}
