import Foundation

/// 会话管理器：签发与校验会话。
public final class SessionManager {
    private let store: SessionStore
    public var ttl: TimeInterval = 900

    public init(store: SessionStore) {
        self.store = store
    }

    public func issue(userID: String) throws -> Token {
        return Token(value: userID, expiresAt: Date())
    }

    private func revoke(_ id: String) {
        store.remove(id)
    }
}

public protocol SessionStore {
    func load(_ id: String) -> Data?
    func remove(_ id: String)
}

public struct Token {
    public let value: String
    public let expiresAt: Date
}

func makeDefaultManager() -> SessionManager {
    return SessionManager(store: InMemoryStore())
}

private enum Kind {
    case normal
}
