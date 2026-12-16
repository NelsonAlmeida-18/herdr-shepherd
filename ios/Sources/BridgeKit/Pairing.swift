import Foundation

/// What the computer's `herdr-bridge pair` QR code carries: where the bridge is and a single-use enrollment token.
public struct PairingOffer: Equatable, Sendable {
    public let base: URL
    public let token: String

    /// Accepts only `herdrbridge://pair?u=<https url>&t=<token>`; anything else is not ours.
    public static func parse(_ s: String) -> PairingOffer? {
        guard let c = URLComponents(string: s.trimmingCharacters(in: .whitespacesAndNewlines)),
              c.scheme == "herdrbridge", c.host == "pair",
              let u = c.queryItems?.first(where: { $0.name == "u" })?.value,
              let t = c.queryItems?.first(where: { $0.name == "t" })?.value,
              (16...64).contains(t.count), t.allSatisfy({ $0.isASCII && ($0.isLetter || $0.isNumber || $0 == "-" || $0 == "_") }),
              let base = URL(string: u), (try? BridgeClient.checkBase(base)) != nil else { return nil }
        return PairingOffer(base: base, token: t)
    }

    public var host: String { base.host ?? base.absoluteString }
}

public enum Pairing {
    /// Sends only the PUBLIC keys. The private keys never leave this phone.
    public static func enroll(_ offer: PairingOffer, reader: any RequestSigner, writer: (any RequestSigner)?) async throws {
        var body: [String: String] = ["token": offer.token, "read_id": reader.keyID, "read_pub": reader.publicKeyBase64]
        if let writer { body["write_id"] = writer.keyID; body["write_pub"] = writer.publicKeyBase64 }
        var req = URLRequest(url: offer.base.appending(path: "v1/enroll"))
        req.httpMethod = "POST"
        req.httpBody = try JSONSerialization.data(withJSONObject: body)
        req.setValue("application/json", forHTTPHeaderField: "Content-Type")
        let cfg = URLSessionConfiguration.ephemeral
        cfg.timeoutIntervalForRequest = 15
        cfg.httpCookieStorage = nil
        let (data, resp): (Data, URLResponse)
        do { (data, resp) = try await URLSession(configuration: cfg).data(for: req) } catch { throw BridgeError.offline(error.localizedDescription) }
        let code = (resp as? HTTPURLResponse)?.statusCode ?? 0
        guard code == 200 else {
            let name = (try? JSONSerialization.jsonObject(with: data) as? [String: String])?["error"] ?? ""
            switch (code, name) {
            case (401, _): throw BridgeError.pairingRejected
            case (409, "already_paired"): throw BridgeError.alreadyPaired(reader.keyID, writer?.keyID)
            case (429, _): throw BridgeError.rateLimited
            default: throw BridgeError.server(name.isEmpty ? "HTTP \(code)" : name)
            }
        }
    }
}
