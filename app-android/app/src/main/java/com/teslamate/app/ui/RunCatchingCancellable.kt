package com.teslamate.app.ui

import kotlinx.coroutines.CancellationException

/**
 * 和 [runCatching] 一样，但**不吞掉协程取消**。
 *
 * ⚠️ runCatching 会捕获 Throwable（含 CancellationException）⇒ 协程被取消时，
 * 旧请求的失败会被写进 error 状态（或迟到的旧结果照样落地）。
 * 这里把取消信号原样上抛；其余异常仍装进 Result.failure。
 */
internal inline fun <T> runCatchingCancellable(block: () -> T): Result<T> =
    try {
        Result.success(block())
    } catch (e: CancellationException) {
        throw e
    } catch (e: Throwable) {
        Result.failure(e)
    }
