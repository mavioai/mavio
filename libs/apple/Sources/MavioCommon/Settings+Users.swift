import MavioDesign
import MavioKit

extension AppModel {
    /// Who switching starts from (docs/accounts.md §3.6, §4.4): the Mavio
    /// account, whose Home's members switch, or the user of the standalone
    /// server signed in to, whose users switch; nil with neither. Whom to
    /// switch to loads again when it changes.
    public var switchingKey: String? {
        if let account { return "account/\(account.id)" }
        return signedInServers.first.map { "server/\($0.id)/\($0.userId)" }
    }

    /// Whom the user signed in can switch to, the current one among them:
    /// the Mavio account's Home's members, or the users of the standalone
    /// server signed in to; none when there is nobody or it does not say.
    public func switchTargets() async -> [SwitchableUser] {
        if account != nil { return (try? await client.homeMembers()) ?? [] }
        guard let server = signedInServers.first else { return [] }
        return await switchableUsers(server)
    }

    /// Switches to user, one of switchTargets, with its PIN, or with its
    /// password once mavio.dev asks for it: to another member of the Mavio
    /// account's Home, or another user of the standalone server. A member
    /// of the Home refuses with a HomeSwitchError, whose asksPassword tells
    /// that its password is needed.
    public func switchTo(_ user: SwitchableUser, pin: String?, password: String? = nil) async throws {
        if account != nil {
            try await switchHomeMember(user.id, pin: pin, password: password)
        } else if let server = signedInServers.first {
            try await switchUser(server.id, to: user.id, pin: pin)
        }
    }

    /// The users of server the session can switch to; none when the server
    /// does not say.
    public func switchableUsers(_ server: ServerRecord) async -> [SwitchableUser] {
        (try? await client.switchableUsers(serverId: server.id)) ?? []
    }

    /// How the user signed in to server signs in: the password, the
    /// passkeys, the authenticator app and the PIN; nil when the server
    /// does not say.
    public func accountSecurity(_ server: ServerRecord) async -> AccountSecurity? {
        try? await client.security(serverId: server.id)
    }

    /// Whether the user signed in to server administers it, nil if the
    /// server does not say.
    public func administers(_ server: ServerRecord) async -> Bool? {
        let response = try? await client.call(
            server.id, Procedure.users("GetCurrentUser"), Mavio_User_V1_GetCurrentUserRequest(),
            as: Mavio_User_V1_GetCurrentUserResponse.self)
        return response?.user.admin
    }
}

extension Mavio_User_V1_User {
    /// What the user is shown as: its display name, else its user name.
    public var shownName: String { displayName.isEmpty ? name : displayName }

    /// The user name to show beside the shown name, nil when they are the
    /// same.
    public var otherName: String? { displayName.isEmpty || displayName == name ? nil : name }
}

extension Error {
    /// Whether switching to a member of the Home needs its password, as
    /// mavio.dev asks after too many wrong PINs.
    public var asksPassword: Bool {
        if case .PasswordRequired? = self as? HomeSwitchError { return true }
        return false
    }

    /// What went wrong switching users, as the web UI tells it: a wrong
    /// PIN, a wait, or what happened.
    public var switchFailure: String {
        switch self as? HomeSwitchError {
        case .WrongPin?: MavioStrings.authWrongPin
        case .Wait?: MavioStrings.authTooManyPins
        case .Unreachable?: MavioStrings.authUnreachable
        default: reason
        }
    }
}
