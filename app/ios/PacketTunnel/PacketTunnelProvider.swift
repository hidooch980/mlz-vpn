// MLZ VPN — iOS Packet Tunnel Provider SKELETON.
//
// This file is NOT compiled by any Xcode project yet and does not make
// a working iOS VPN. It marks the exact integration points for when an
// Apple Developer account, a macOS build machine and the
// NetworkExtension entitlement exist (see ../README.md). Nothing here
// claims a live iOS build.

import NetworkExtension

final class PacketTunnelProvider: NEPacketTunnelProvider {

    override func startTunnel(
        options: [String: NSObject]?,
        completionHandler: @escaping (Error?) -> Void
    ) {
        // TODO(ios): build the Go core with gomobile (-target=ios),
        // start it with the tunnel file descriptor from
        // packetFlow, then apply NEPacketTunnelNetworkSettings
        // (tunnelRemoteAddress, IPv4/IPv6 settings, DNS) only after
        // the core reports ready. Fail closed: on any error call
        // completionHandler(error) and never report a fake tunnel.
        completionHandler(
            NSError(
                domain: "com.mlzvpn.app.PacketTunnel",
                code: -1,
                userInfo: [
                    NSLocalizedDescriptionKey:
                        "MLZ VPN iOS is a skeleton; the tunnel is not implemented yet."
                ]
            )
        )
    }

    override func stopTunnel(
        with reason: NEProviderStopReason,
        completionHandler: @escaping () -> Void
    ) {
        // TODO(ios): stop the Go core and release the tunnel settings.
        completionHandler()
    }

    override func handleAppMessage(
        _ messageData: Data,
        completionHandler: ((Data?) -> Void)?
    ) {
        // TODO(ios): status/settings IPC with the containing app via
        // the App Group container, mirroring the Android bridge.
        completionHandler?(nil)
    }
}
