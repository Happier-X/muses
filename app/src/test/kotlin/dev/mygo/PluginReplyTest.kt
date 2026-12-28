package dev.mygo

import com.muses.player.core.scrape.HostNotice
import kotlinx.coroutines.*
import org.junit.Assert.assertEquals
import org.junit.Test

class PluginReplyTest {
    private class Answer(private val afterSuccess: () -> Unit = {}) : PluginReply {
        val events = mutableListOf<String>()

        override fun success(result: Any?) {
            events.add(result.toString())
            afterSuccess()
        }

        override fun failure(error: PluginFailure) {
            events.add(error.code)
        }
    }

    @Test fun cancelledBeforeStart() = runBlocking {
        val scope = CoroutineScope(Job().apply { cancel() })
        val answer = Answer()
        scope.replyToPlugin(answer, { HostNotice.Inactive }) { error("不应调用宿主") }.join()
        assertEquals(listOf("Inactive"), answer.events)
    }

    @Test fun cancelledDuringCall() = runBlocking {
        val started = CompletableDeferred<Unit>()
        val answer = Answer()
        val job = replyToPlugin(answer, { HostNotice.Inactive }) {
            started.complete(Unit)
            awaitCancellation()
        }
        started.await()
        job.cancelAndJoin()
        assertEquals(listOf("Inactive"), answer.events)
    }

    @Test fun cancelledAfterSuccess() = runBlocking {
        val scope = CoroutineScope(Job())
        val answer = Answer { scope.cancel() }
        scope.replyToPlugin(answer, { HostNotice.Inactive }) { "完成" }.join()
        assertEquals(listOf("完成"), answer.events)
    }

    @Test fun failedCall() = runBlocking {
        val answer = Answer()
        replyToPlugin(answer, { HostNotice.Inactive }) { error("读取失败") }.join()
        assertEquals(listOf("Muses"), answer.events)
    }
}
