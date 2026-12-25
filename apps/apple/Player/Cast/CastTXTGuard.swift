#if os(iOS)
import Foundation
import ObjectiveC

/// Keeps one device on the network from ending the app (#1705). A Bonjour TXT record may hold a
/// key with no `=`; Foundation gives such a key `NSNull` for a value, and the Google Cast SDK
/// (4.8.4 and 4.8.6) reads every value as `Data`, so a device that advertises `_googlecast._tcp`
/// with one crashes every app that is looking for a TV. The SDK reads each record through one
/// method, its own `gck_TXTRecordDictionary` on `NetService`: here its answer loses the keys
/// with no value, which the SDK then takes as not sent.
enum CastTXTGuard {
    private static let selector = NSSelectorFromString("gck_TXTRecordDictionary")

    /// True once the SDK's method is guarded. False: this SDK has no such method, so a newer
    /// one reads records in another way, and Cast must not start before it is looked at.
    @MainActor static let installed: Bool = {
        guard let method = class_getInstanceMethod(NetService.self, selector) else { return false }
        typealias Read = @convention(c) (NetService, Selector) -> NSDictionary?
        let read = unsafeBitCast(method_getImplementation(method), to: Read.self)
        let guarded: @convention(block) (NetService) -> NSDictionary? = { service in
            read(service, selector).map(withValues)
        }
        method_setImplementation(method, imp_implementationWithBlock(guarded))
        return true
    }()

    /// The record without the keys that have no value.
    static func withValues(_ record: NSDictionary) -> NSDictionary {
        let bare = record.allKeys.filter { !(record[$0] is Data) }
        guard !bare.isEmpty else { return record }
        let kept = NSMutableDictionary(dictionary: record)
        kept.removeObjects(forKeys: bare)
        return kept
    }
}
#endif
