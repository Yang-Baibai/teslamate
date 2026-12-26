package com.teslamate.app.ui

import com.teslamate.app.Api
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.Closeable
import java.net.InetAddress
import java.net.ServerSocket
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import kotlin.concurrent.thread

/**
 * 记录页加载的接线测试（2026-12-27：并行化 / 单飞 / 切车守卫 / 错误隔离 / 取消）。
 *
 * 本机假服务端：
 * - 6 个端点到达后等同一个 6 道闸门 ⇒ 串行加载会卡超时，并行才能一起过闸；
 * - 记每个端点的命中次数 ⇒ 单飞时第二轮不应再发；
 * - 加载途中 clear() ⇒ 迟到的旧结果不许写进来；
 * - 指定端点回 500 ⇒ 其余端点照常落地、各自错误隔离。
 */
class RecordsStoreTest {

    private class FakeApiServer(
        private val barrier: CountDownLatch,
        private val gate: CountDownLatch? = null,
        private val failSuffix: String? = null,
    ) : Closeable {
        val hits = ConcurrentHashMap<String, AtomicInteger>()
        val timedOut = AtomicBoolean(false)
        private val server = ServerSocket(0, 50, InetAddress.getByName("127.0.0.1"))
        private val running = AtomicBoolean(true)

        init {
            thread(isDaemon = true) {
                while (running.get()) {
                    val socket = runCatching { server.accept() }.getOrNull() ?: break
                    thread(isDaemon = true) {
                        socket.use { s ->
                            val reader = s.getInputStream().bufferedReader()
                            val line = reader.readLine().orEmpty()
                            val path = line.split(" ").getOrNull(1)?.substringBefore("?") ?: ""
                            hits.computeIfAbsent(path) { AtomicInteger(0) }.incrementAndGet()
                            // 读完请求头（到空行再回）
                            while (true) {
                                val h = reader.readLine() ?: break
                                if (h.isEmpty()) break
                            }
                            // 等齐 6 个端点（串行加载过不了这道闸）
                            barrier.countDown()
                            if (!barrier.await(4, TimeUnit.SECONDS)) timedOut.set(true)
                            gate?.await(5, TimeUnit.SECONDS)
                            val fail = failSuffix != null && path.endsWith(failSuffix)
                            val bytes = (if (fail) "{\"error\":\"boom\"}" else responseFor(path)).toByteArray()
                            val statusLine = if (fail) "HTTP/1.1 500 Internal Server Error" else "HTTP/1.1 200 OK"
                            val out = s.getOutputStream()
                            out.write(
                                (statusLine + "\r\nContent-Type: application/json\r\n" +
                                    "Content-Length: ${bytes.size}\r\nConnection: close\r\n\r\n").toByteArray()
                            )
                            out.write(bytes)
                            out.flush()
                        }
                    }
                }
            }
        }

        private fun responseFor(path: String): String = when {
            path.endsWith("/drives") || path.endsWith("/charges") || path.endsWith("/route_plans") -> "[]"
            else -> "{}"
        }

        val port: Int get() = server.localPort

        override fun close() {
            running.set(false)
            runCatching { server.close() }
        }
    }

    @Test
    fun loadFiresSixRequestsInParallel() = runBlocking {
        val barrier = CountDownLatch(6)
        FakeApiServer(barrier).use { srv ->
            val api = Api.create("http://127.0.0.1:${srv.port}", "test-token")
            val store = RecordsStore()
            store.load(api, 1)
            assertFalse("六个端点必须能同时在途（串行会卡在闸门上） hits=${srv.hits}", srv.timedOut.get())
            assertEquals(6, srv.hits.size)
            assertEquals(6, srv.hits.values.sumOf { it.get() })
            assertNull(store.error)
            assertFalse(store.loading)
            assertFalse(store.refreshing)
        }
    }

    @Test
    fun concurrentLoadForSameCarDoesNotDuplicateRequests() = runBlocking {
        val barrier = CountDownLatch(6)
        val gate = CountDownLatch(1)
        FakeApiServer(barrier, gate).use { srv ->
            val api = Api.create("http://127.0.0.1:${srv.port}", "test-token")
            val store = RecordsStore()
            val first = launch(Dispatchers.Default, start = CoroutineStart.UNDISPATCHED) {
                store.load(api, 1)
            }
            assertTrue("hits=${srv.hits}", barrier.await(4, TimeUnit.SECONDS))
            // 同车第二轮调用：单飞应立刻返回、不再发请求
            store.load(api, 1)
            gate.countDown()
            first.join()
            assertEquals(6, srv.hits.size)
            assertEquals(6, srv.hits.values.sumOf { it.get() })
            assertFalse(store.loading)
        }
    }

    @Test
    fun clearDuringLoadDiscardsStaleResult() = runBlocking {
        val barrier = CountDownLatch(6)
        val gate = CountDownLatch(1)
        FakeApiServer(barrier, gate).use { srv ->
            val api = Api.create("http://127.0.0.1:${srv.port}", "test-token")
            val store = RecordsStore()
            val load = launch(Dispatchers.Default, start = CoroutineStart.UNDISPATCHED) {
                store.load(api, 1)
            }
            assertTrue(barrier.await(4, TimeUnit.SECONDS))
            store.clear()
            gate.countDown()
            load.join()
            assertTrue("切车后迟到的旧结果不许写进来", store.drives.isEmpty())
            assertTrue("clear() 后应保持等待新数据的 loading", store.loading)
        }
    }

    @Test
    fun partialFailureIsolatesEachEndpoint() = runBlocking {
        val barrier = CountDownLatch(6)
        FakeApiServer(barrier, failSuffix = "/route_plans").use { srv ->
            val api = Api.create("http://127.0.0.1:${srv.port}", "test-token")
            val store = RecordsStore()
            store.load(api, 1)
            assertNull("route_plans 失败应被隔离，drives/charges 仍成功", store.error)
            assertNull(store.chargeError)
            assertTrue(store.routeTemplates.isEmpty())
            assertFalse(store.loading)
            assertFalse(store.refreshing)
        }
    }

    @Test
    fun cancelledLoadDoesNotWriteError() = runBlocking {
        val barrier = CountDownLatch(6)
        val gate = CountDownLatch(1)
        FakeApiServer(barrier, gate).use { srv ->
            val api = Api.create("http://127.0.0.1:${srv.port}", "test-token")
            val store = RecordsStore()
            val job = launch(Dispatchers.Default, start = CoroutineStart.UNDISPATCHED) {
                store.load(api, 1)
            }
            assertTrue(barrier.await(4, TimeUnit.SECONDS))
            job.cancel()
            gate.countDown()
            job.join()
            assertTrue(job.isCancelled)
            assertNull("协程取消不应被当成错误写进 error", store.error)
            assertTrue(store.drives.isEmpty())
            assertFalse(store.loading)
        }
    }
}
