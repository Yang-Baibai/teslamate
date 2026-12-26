package com.teslamate.app

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Test
import java.net.InetAddress
import java.net.ServerSocket
import java.util.concurrent.atomic.AtomicInteger
import kotlin.concurrent.thread

/**
 * ⚠️ **v0.247.0**：公网入口（海外 ingress）跨境握手实测 1–6 秒且偶发超 6 秒
 * ⇒ App 原来 connectTimeout=6s 且 GET 不重试 ⇒ 偶发「长时间转圈后超时」。
 * 这里钉住：超时数值（15s / 30s / 2 次尝试）与 GET 读 body 失败后自动重试一次。
 */
class ApiNetworkResilienceTest {

    @Test
    fun timeoutsPinnedForCrossBorderFunnel() {
        assertEquals(15L, Api.CONNECT_TIMEOUT_SECONDS)
        assertEquals(30L, Api.READ_TIMEOUT_SECONDS)
        assertEquals(2, Api.GET_ATTEMPTS)
    }

    @Test
    fun getRetriesOnceWhenBodyReadFails() {
        val server = ServerSocket(0, 5, InetAddress.getByName("127.0.0.1"))
        val requests = AtomicInteger(0)
        val worker = thread(isDaemon = true) {
            // 第一次：声明 Content-Length=10 但只发 2 字节就断开 ⇒ 读 body 抛 IOException
            runCatching {
                server.accept().use { s ->
                    requests.incrementAndGet()
                    s.getInputStream().read(ByteArray(2048))
                    s.getOutputStream().write(
                        "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 10\r\n\r\n[]".toByteArray()
                    )
                    s.getOutputStream().flush()
                }
            }
            // 第二次：完整响应 []
            runCatching {
                server.accept().use { s ->
                    requests.incrementAndGet()
                    s.getInputStream().read(ByteArray(2048))
                    s.getOutputStream().write(
                        "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 2\r\nConnection: close\r\n\r\n[]".toByteArray()
                    )
                    s.getOutputStream().flush()
                }
            }
        }
        try {
            val api = Api.create("http://127.0.0.1:${server.localPort}", "test-token")
            assertNotNull(api)
            val cars = api!!.cars()
            assertEquals(0, cars.size)
            assertEquals(2, requests.get())
        } finally {
            server.close()
            worker.join(3000)
        }
    }
}
