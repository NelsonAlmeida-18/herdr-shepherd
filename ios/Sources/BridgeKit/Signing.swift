import CryptoKit
import Foundation
import LocalAuthentication
import Security

public protocol RequestSigner: Sendable {
    var keyID: String { get }
    /// ECDSA P-256 / SHA-256, DER encoded. May present Face ID.
    func sign(_ message: Data) async throws -> Data
    var publicKeyBase64: String { get }
    var isHardwareBacked: Bool { get }
}

/// One biometric check that stays valid for a user-chosen window (0 = prompt every signature).
/// The window lives only in memory: leaving the foreground or quitting the app ends it.
public final class AuthWindow: @unchecked Sendable {
    public static let shared = AuthWindow()
    public static let ttlKey = "writeAuthTTL"
    public static let maxTTL: TimeInterval = 300
    public static let defaultTTL: TimeInterval = 60

    public static var ttl: TimeInterval {
        let v = UserDefaults.standard.object(forKey: ttlKey) as? Double ?? defaultTTL
        return min(max(v, 0), maxTTL)
    }

    private let lock = NSLock()
    private var ctx: LAContext?
    private var expiry = Date.distantPast

    private func live() -> LAContext? {
        lock.lock(); defer { lock.unlock() }
        guard let c = ctx, Date() < expiry else { ctx?.invalidate(); ctx = nil; return nil }
        return c
    }

    /// A context authenticated within the window; prompts if there is none.
    public func context(policy: LAPolicy, reason: String) async throws -> LAContext {
        if let c = live() { return c }
        let c = LAContext()
        try await c.evaluatePolicy(policy, localizedReason: reason)
        remember(c)
        return c
    }

    private func remember(_ c: LAContext) {
        let ttl = Self.ttl
        lock.lock(); defer { lock.unlock() }
        ctx = ttl > 0 ? c : nil; expiry = Date().addingTimeInterval(ttl)
    }

    public var isOpen: Bool { live() != nil }

    /// Seconds left in the current window, or 0.
    public var remaining: TimeInterval {
        guard live() != nil else { return 0 }
        lock.lock(); defer { lock.unlock() }
        return max(0, expiry.timeIntervalSinceNow)
    }

    public func lockNow() {
        lock.lock(); ctx?.invalidate(); ctx = nil; expiry = .distantPast; lock.unlock()
    }
}

public struct SoftwareSigner: RequestSigner, @unchecked Sendable {
    public let keyID: String
    let key: P256.Signing.PrivateKey
    let requireBiometrics: Bool

    public init(keyID: String, key: P256.Signing.PrivateKey = .init(), requireBiometrics: Bool = false) {
        self.keyID = keyID; self.key = key; self.requireBiometrics = requireBiometrics
    }
    public var publicKeyBase64: String { key.publicKey.derRepresentation.base64EncodedString() }
    public var isHardwareBacked: Bool { false }

    public func sign(_ message: Data) async throws -> Data {
        if requireBiometrics {
            _ = try await AuthWindow.shared.context(policy: .deviceOwnerAuthentication, reason: "Authorize actions on your agent")
        }
        return try key.signature(for: message).derRepresentation
    }
}

public struct SecureEnclaveSigner: RequestSigner, @unchecked Sendable {
    public let keyID: String
    let key: SecureEnclave.P256.Signing.PrivateKey
    let requireBiometrics: Bool
    let blob: Data

    public var publicKeyBase64: String { key.publicKey.derRepresentation.base64EncodedString() }
    public var isHardwareBacked: Bool { true }

    public func sign(_ message: Data) async throws -> Data {
        // CryptoKit blocks while the Face ID sheet is up, so keep it off the main actor.
        guard requireBiometrics, AuthWindow.ttl > 0 else {
            return try await Task.detached { try key.signature(for: message).derRepresentation }.value
        }
        // Authenticate once via LAContext, then let the enclave reuse it until the window closes.
        let ctx = try await AuthWindow.shared.context(policy: .deviceOwnerAuthenticationWithBiometrics, reason: "Authorize actions on your agent")
        let k = try SecureEnclave.P256.Signing.PrivateKey(dataRepresentation: blob, authenticationContext: ctx)
        return try await Task.detached { try k.signature(for: message).derRepresentation }.value
    }

    init(keyID: String, blob: Data, requireBiometrics: Bool) throws {
        self.keyID = keyID; self.blob = blob; self.requireBiometrics = requireBiometrics
        self.key = try .init(dataRepresentation: blob)
    }

    static func create(keyID: String, biometric: Bool) throws -> (SecureEnclaveSigner, Data) {
        var flags: SecAccessControlCreateFlags = [.privateKeyUsage]
        #if !targetEnvironment(simulator) // the Simulator has no biometric hardware to bind to
        if biometric { flags.insert(.biometryCurrentSet) }
        #endif
        var err: Unmanaged<CFError>?
        guard let ac = SecAccessControlCreateWithFlags(nil, kSecAttrAccessibleWhenPasscodeSetThisDeviceOnly, flags, &err) else {
            throw err!.takeRetainedValue()
        }
        let k = try SecureEnclave.P256.Signing.PrivateKey(accessControl: ac)
        return (try SecureEnclaveSigner(keyID: keyID, blob: k.dataRepresentation, requireBiometrics: biometric), k.dataRepresentation)
    }
}

/// Two independent keys: `<base>-read` (no prompt) and `<base>-write` (Face ID, reusable for `AuthWindow.ttl` seconds).
/// Compromise or revocation of one never affects the other. `<base>` is unique per install (e.g. `anas-iphone-3f9a`),
/// so any number of phones can pair with one bridge. Installs from before this change keep `phone`.
public enum KeyVault {
    private static let baseKey = "keyBase"
    public static var base: String { UserDefaults.standard.string(forKey: baseKey) ?? "phone" }
    public static var readID: String { base + "-read" }
    public static var writeID: String { base + "-write" }

    /// Picks a fresh identity the bridge has never seen. Call before creating keys for a new pairing.
    public static func newIdentity(deviceName: String) {
        let slug = String(deviceName.lowercased().map { $0.isASCII && ($0.isLetter || $0.isNumber) ? $0 : "-" }.prefix(18))
            .split(separator: "-").joined(separator: "-")
        let rand = String(format: "%04x", UInt16.random(in: .min ... .max))
        UserDefaults.standard.set((slug.isEmpty ? "phone" : slug) + "-" + rand, forKey: baseKey)
    }
    private static let service = "dev.herdrmobile.keys"

    public static func signer(id: String, createIfMissing: Bool) throws -> (any RequestSigner)? {
        let biometric = id == writeID
        if let blob = try keychainGet(id) {
            if blob.first == 0x01 { return try SecureEnclaveSigner(keyID: id, blob: Data(blob.dropFirst()), requireBiometrics: biometric) }
            return SoftwareSigner(keyID: id, key: try .init(rawRepresentation: blob.dropFirst()), requireBiometrics: biometric)
        }
        guard createIfMissing else { return nil }
        if SecureEnclave.isAvailable {
            let (s, data) = try SecureEnclaveSigner.create(keyID: id, biometric: biometric)
            try keychainSet(id, Data([0x01]) + data)
            return s
        }
        let k = P256.Signing.PrivateKey()
        try keychainSet(id, Data([0x02]) + k.rawRepresentation)
        return SoftwareSigner(keyID: id, key: k, requireBiometrics: biometric)
    }

    public static func forget() {
        for id in [readID, writeID] {
            SecItemDelete([kSecClass: kSecClassGenericPassword, kSecAttrService: service, kSecAttrAccount: id] as CFDictionary)
        }
        UserDefaults.standard.removeObject(forKey: baseKey)
    }

    private static func keychainGet(_ id: String) throws -> Data? {
        var out: CFTypeRef?
        let st = SecItemCopyMatching([kSecClass: kSecClassGenericPassword, kSecAttrService: service, kSecAttrAccount: id,
                                      kSecReturnData: true] as CFDictionary, &out)
        if st == errSecItemNotFound { return nil }
        guard st == errSecSuccess, let d = out as? Data else { throw NSError(domain: NSOSStatusErrorDomain, code: Int(st)) }
        return d
    }

    private static func keychainSet(_ id: String, _ data: Data) throws {
        let st = SecItemAdd([kSecClass: kSecClassGenericPassword, kSecAttrService: service, kSecAttrAccount: id,
                             kSecValueData: data, kSecAttrAccessible: kSecAttrAccessibleWhenUnlockedThisDeviceOnly] as CFDictionary, nil)
        guard st == errSecSuccess else { throw NSError(domain: NSOSStatusErrorDomain, code: Int(st)) }
    }
}

/// Canonical string the bridge verifies; must stay byte-identical to bridge/auth.go signingString.
public func signingString(method: String, requestURI: String, ts: Int, nonce: String, body: Data) -> Data {
    let h = SHA256.hash(data: body).map { String(format: "%02x", $0) }.joined()
    return Data("herdr-bridge-v1\n\(method)\n\(requestURI)\n\(ts)\n\(nonce)\n\(h)".utf8)
}
