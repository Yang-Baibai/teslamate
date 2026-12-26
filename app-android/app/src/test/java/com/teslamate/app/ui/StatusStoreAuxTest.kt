package com.teslamate.app.ui

import com.teslamate.app.Api
import com.teslamate.app.CarStatus
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Test
import java.io.Closeable
import java.net.InetAddress
import java.net.ServerSocket
import java.time.Instant
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger
import kotlin.concurrent.thread

/**
 * 车况页辅助数据（drives + consumption_model）的去重 / 补拉测试（2026-12-27）。
 *
 * 钉住的规则：同车只拉一次；行驶中（moving_now=true）里程递增不重拉；
 * 停车后补拉一次；停车态里程变化补拉一次；moving_now=null（不知道）不触发；force 必拉。
 */
class StatusStoreAuxTest {

    private class FakeAuxServer : Closeable {
        val hits = ConcurrentHashMap<String, AtomicInteger>()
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
                            while (true) {
                                val h = reader.readLine() ?: break
                                if (h.isEmpty()) break
                            }
                            val body = if (path.endsWith("/drives")) "[]" else "{}"
                            val bytes = body.toByteArray()
                            val out = s.getOutputStream()
                            out.write(
                                ("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n" +
                                    "Content-Length: ${bytes.size}\r\nConnection: close\r\n\r\n").toByteArray()
                            )
                            out.write(bytes)
                            out.flush()
                        }
                    }
                }
            }
        }

        val port: Int get() = server.localPort
        val total: Int get() = hits.values.sumOf { it.get() }

        override fun close() {
            running.set(false)
            runCatching { server.close() }
        }
    }

    private fun status(moving: Boolean? = null, odo: Double? = null) = CarStatus(
        car_id = 1,
        updated_at = Instant.parse("2026-12-27T00:00:00Z"),
        moving_now = moving,
        odometer = odo,
    )

    @Test
    fun sameCarLoadsAuxOnlyOnce() = runBlocking {
        FakeAuxServer().use { srv ->
            val api = Api.create("http://127.0.0.1:${srv.port}", "test-token")
            val store = StatusStore()
            store.loadAux(api, 1, status(moving = false, odo = 100.0))
            store.loadAux(api, 1, status(moving = false, odo = 100.0))
            assertEquals(2, srv.total)
        }
    }

    @Test
    fun movingDoesNotRefetchUntilParked() = runBlocking {
        FakeAuxServer().use { srv ->
            val api = Api.create("http://127.0.0.1:${srv.port}", "test-token")
            val store = StatusStore()
            store.loadAux(api, 1, status(moving = true, odo = 100.0))
            assertEquals(2, srv.total)
            // 行驶中 /status 每 15 秒刷新、里程递增 ⇒ 不许重拉
            store.loadAux(api, 1, status(moving = true, odo = 101.0))
            store.loadAux(api, 1, status(moving = true, odo = 102.0))
            assertEquals(2, srv.total)
            // 停车后补拉一次
            store.loadAux(api, 1, status(moving = false, odo = 103.0))
            assertEquals(4, srv.total)
            // 之后不动就不再拉
            store.loadAux(api, 1, status(moving = false, odo = 103.0))
            assertEquals(4, srv.total)
        }
    }

    @Test
    fun odometerChangeWhileParkedRefetchesOnce() = runBlocking {
        FakeAuxServer().use { srv ->
            val api = Api.create("http://127.0.0.1:${srv.port}", "test-token")
            val store = StatusStore()
            store.loadAux(api, 1, status(moving = false, odo = 100.0))
            store.loadAux(api, 1, status(moving = false, odo = 120.0))
            assertEquals(4, srv.total)
            store.loadAux(api, 1, status(moving = false, odo = 120.0))
            assertEquals(4, srv.total)
        }
    }

    @Test
    fun unknownMovingOrOdometerDoesNotTrigger() = runBlocking {
        FakeAuxServer().use { srv ->
            val api = Api.create("http://127.0.0.1:${srv.port}", "test-token")
            val store = StatusStore()
            store.loadAux(api, 1, status(moving = false, odo = 100.0))
            // 不知道 state / 里程 ⇒ 不触发（也不覆盖基准里程）
            store.loadAux(api, 1, status(moving = null, odo = 130.0))
            store.loadAux(api, 1, status(moving = null, odo = null))
            assertEquals(2, srv.total)
        }
    }

    @Test
    fun forceAndClearCacheBypassDedupe() = runBlocking {
        FakeAuxServer().use { srv ->
            val api = Api.create("http://127.0.0.1:${srv.port}", "test-token")
            val store = StatusStore()
            store.loadAux(api, 1, status(moving = false, odo = 100.0))
            store.loadAux(api, 1, status(moving = false, odo = 100.0), force = true)
            assertEquals(4, srv.total)
            store.clearCache()
            store.loadAux(api, 1, status(moving = false, odo = 100.0))
            assertEquals(6, srv.total)
        }
    }
}
