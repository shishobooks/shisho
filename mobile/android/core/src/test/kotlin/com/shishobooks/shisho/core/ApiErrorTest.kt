package com.shishobooks.shisho.core

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFailsWith
import kotlin.test.assertNull

class ApiErrorTest {
    private fun error(status: Int, code: String, headers: Map<String, String?> = emptyMap()) =
        ApiClient.errorFor(status, headers, """{"error":{"code":"$code","message":"m","status_code":$status}}""".encodeToByteArray())

    @Test
    fun recognizesTheServersCodes() {
        assertEquals<ApiError>(ApiError.DemoMode, error(403, "demo_mode"))
        assertEquals<ApiError>(ApiError.AppTooOld("v0.12.0"), error(426, "app_update_required", mapOf("X-Shisho-Server-Version" to "v0.12.0")))
        assertEquals<ApiError>(ApiError.ServerTooOld(null), error(426, "server_update_required"))
        assertEquals<ApiError>(ApiError.SignedOut, error(401, "unauthorized"))
        assertEquals<ApiError>(ApiError.ServerReplaced, error(409, "server_replaced"))
        assertEquals<ApiError>(ApiError.PasswordResetRequired, error(403, "password_reset_required"))
        assertEquals<ApiError>(ApiError.NoAccess, error(403, "forbidden"))
        assertEquals<ApiError>(ApiError.Server(500, "m"), error(500, "internal_server_error"))
    }

    /**
     * Only Shisho's own refusal signs the device out. A 401 or 403 from
     * something in front of the server, such as an authentication proxy,
     * keeps the credential and says what answered.
     */
    @Test
    fun refusalsWithoutShishosBodyCameFromAProxy() {
        val page = "<html><body>Sign in to Authelia</body></html>".encodeToByteArray()
        assertEquals<ApiError>(ApiError.BlockedByProxy, ApiClient.errorFor(401, emptyMap(), page))
        assertEquals<ApiError>(ApiError.BlockedByProxy, ApiClient.errorFor(403, emptyMap(), page))
        assertEquals<ApiError>(ApiError.BlockedByProxy, ApiClient.errorFor(401, emptyMap(), """{"message":"Unauthorized"}""".encodeToByteArray()))
        assertEquals<ApiError>(ApiError.BlockedByProxy, error(401, "session_expired"))
    }

    /**
     * The API types decode leniently, so any JSON decodes. A feed page or a
     * sign-in without the fields only Shisho sends came from something else,
     * and must not change what's on the device.
     */
    @Test
    fun responsesNeedShishosFields() {
        val unrelated = """{"status":"ok"}""".encodeToByteArray()
        assertFailsWith<ApiError.ServerPredatesApp> { ApiClient.feedPage(unrelated) }
        assertFailsWith<ApiError.ServerPredatesApp> { ApiClient.signInResponse(unrelated) }
        assertFailsWith<ApiError.ServerPredatesApp> { ApiClient.feedPage("<html>".encodeToByteArray()) }

        // A page that doesn't say whether more follow could end a download
        // from the start early.
        assertFailsWith<ApiError.ServerPredatesApp> { ApiClient.feedPage("""{"entries":[],"cursor":42}""".encodeToByteArray()) }
        val page = """{"entries":[],"cursor":0,"has_more":false,"start_over":false,"expired_through":0}""".encodeToByteArray()
        assertEquals(0, ApiClient.feedPage(page).cursor)
        assertNull(ApiClient.feedAccess(page))
        val signIn = ApiClient.signInResponse("""{"credential":"abc","device_id":"dev-3","user":{"id":1,"username":"u"},"server":{}}""".encodeToByteArray())
        assertEquals("abc", signIn.credential)
    }

    /** A refused redirect names the server it points at, in the form the app's address field takes. */
    @Test
    fun aRefusedRedirectNamesTheServer() {
        assertEquals<ApiError>(
            ApiError.Redirected("https://other.example.net/shisho"),
            ApiClient.errorFor(307, mapOf("Location" to "https://other.example.net/shisho/mobile/sign-in"), ByteArray(0)),
        )
    }
}
