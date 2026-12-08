import XCTest
@testable import Shisho

final class APIErrorTests: XCTestCase {
    private func error(_ status: Int, _ code: String, headers: [String: String] = [:]) -> APIError {
        let response = HTTPURLResponse(url: URL(string: "https://example.com")!, statusCode: status, httpVersion: nil, headerFields: headers)!
        let body = Data(#"{"error":{"code":"\#(code)","message":"m","status_code":\#(status)}}"#.utf8)
        return APIClient.error(status: status, response: response, body: body)
    }

    /// Only a failure before any connection to the server proves a request
    /// never reached it. The network going away can end one already sent.
    func testWhichFailuresMeanARequestNeverReachedTheServer() {
        for code in [URLError.Code.cannotFindHost, .dnsLookupFailed, .cannotConnectToHost, .serverCertificateUntrusted] {
            XCTAssertTrue(APIClient.neverSent(URLError(code)), "\(code)")
        }
        for code in [URLError.Code.timedOut, .networkConnectionLost, .cancelled, .badServerResponse, .notConnectedToInternet,
                     .dataNotAllowed] {
            XCTAssertFalse(APIClient.neverSent(URLError(code)), "\(code)")
        }
    }

    func testRecognizesTheServersCodes() {
        XCTAssertEqual(error(403, "demo_mode"), .demoMode)
        XCTAssertEqual(error(426, "app_update_required", headers: ["X-Shisho-Server-Version": "v0.12.0"]), .appTooOld(serverVersion: "v0.12.0"))
        XCTAssertEqual(error(426, "server_update_required"), .serverTooOld(serverVersion: nil))
        XCTAssertEqual(error(401, "unauthorized"), .signedOut)
        XCTAssertEqual(error(409, "server_replaced"), .serverReplaced)
        XCTAssertEqual(error(403, "password_reset_required"), .passwordResetRequired)
        XCTAssertEqual(error(500, "internal_server_error"), .server(status: 500, message: "m"))
    }

    /// Only Shisho's own refusal signs the device out. A 401 or 403 from
    /// something in front of the server, such as an authentication proxy,
    /// keeps the credential and says what answered.
    func testRefusalsWithoutShishosBodyCameFromAProxy() {
        let response = { (status: Int) in HTTPURLResponse(url: URL(string: "https://example.com")!, statusCode: status, httpVersion: nil, headerFields: nil)! }
        let page = Data("<html><body>Sign in to Authelia</body></html>".utf8)
        XCTAssertEqual(APIClient.error(status: 401, response: response(401), body: page), .blockedByProxy)
        XCTAssertEqual(APIClient.error(status: 403, response: response(403), body: page), .blockedByProxy)
        XCTAssertEqual(APIClient.error(status: 401, response: response(401), body: Data(#"{"message":"Unauthorized"}"#.utf8)), .blockedByProxy)
        XCTAssertEqual(error(401, "session_expired"), .blockedByProxy)
        XCTAssertEqual(error(403, "forbidden"), .noAccess)
    }

    /// The API types decode leniently, so any JSON decodes. A feed page or a
    /// sign-in without the fields only Shisho sends came from something
    /// else, and must not change what's on the device.
    func testResponsesNeedShishosFields() throws {
        let unrelated = Data(#"{"status":"ok"}"#.utf8)
        XCTAssertThrowsError(try APIClient.feedPage(unrelated)) { XCTAssertEqual($0 as? APIError, .serverPredatesApp) }
        XCTAssertThrowsError(try APIClient.signInResponse(unrelated)) { XCTAssertEqual($0 as? APIError, .serverPredatesApp) }

        // A page that doesn't say whether more follow could end a download
        // from the start early.
        XCTAssertThrowsError(try APIClient.feedPage(Data(#"{"entries":[],"cursor":42}"#.utf8)))
        let page = try APIClient.feedPage(Data(#"{"entries":[],"cursor":0,"has_more":false,"start_over":false,"expired_through":0}"#.utf8))
        XCTAssertEqual(page.cursor, 0)
        let signIn = try APIClient.signInResponse(Data(#"{"credential":"abc","device_id":"dev-3","user":{"id":1,"username":"u"},"server":{}}"#.utf8))
        XCTAssertEqual(signIn.credential, "abc")
    }

    /// A refused redirect names the server it points at, in the form the
    /// app's address field takes.
    func testARefusedRedirectNamesTheServer() {
        let response = HTTPURLResponse(url: URL(string: "https://example.com")!, statusCode: 307, httpVersion: nil,
                                       headerFields: ["Location": "https://other.example.net/shisho/mobile/sign-in"])!
        guard case .server(_, let message) = APIClient.error(status: 307, response: response, body: Data()) else {
            return XCTFail("a refused redirect is a server message")
        }
        XCTAssertTrue(message.contains("https://other.example.net/shisho"), message)
        XCTAssertFalse(message.contains("mobile/sign-in"), message)
    }

    func testMessagesNameBothVersions() {
        let tooOld = Messages.signIn(.serverTooOld(serverVersion: "v0.10.0"))
        XCTAssertTrue(tooOld.contains("v0.10.0"), tooOld)
        XCTAssertTrue(tooOld.contains(Installation.appVersion), tooOld)
        let predates = Messages.signIn(.serverPredatesApp)
        XCTAssertTrue(predates.contains(Installation.minimumServerVersion), predates)
        XCTAssertTrue(Messages.isAppTooOld(.appTooOld(serverVersion: nil)))
    }

    /// A certificate the device doesn't trust says so, rather than that the
    /// server can't be reached, and how to fix it.
    func testAnUntrustedCertificateIsNamed() {
        for code in [URLError.Code.serverCertificateUntrusted, .serverCertificateHasUnknownRoot, .serverCertificateHasBadDate,
                     .serverCertificateNotYetValid] {
            XCTAssertEqual(APIClient.transportError(URLError(code)), .untrustedCertificate, "\(code)")
        }
        XCTAssertEqual(APIClient.transportError(URLError(.secureConnectionFailed)),
                       .unreachable(URLError(.secureConnectionFailed).localizedDescription))
        XCTAssertEqual(Messages.signIn(.untrustedCertificate),
                       "This device doesn't trust the server's certificate. If the server uses its own certificate, install its root certificate in the device's settings, then try again.")
    }
}
