import AppKit

enum PaperTickets: String {
    case system, light, dark

    // 첫 프레임에는 웹이 알려 준 밝기 설정만 쓴다. 시스템의 현재 밝기는 저장하지 않는다.
    private static let key = "rp.theme"
    static var hasPreference: Bool { UserDefaults.standard.string(forKey: key) != nil }
    static var preference: PaperTickets {
        get { UserDefaults.standard.string(forKey: key).flatMap(Self.init(rawValue:)) ?? .system }
        set { UserDefaults.standard.set(newValue.rawValue, forKey: key) }
    }

    var appearance: NSAppearance? {
        switch self {
        case .system: return nil
        case .light: return NSAppearance(named: .aqua)
        case .dark: return NSAppearance(named: .darkAqua)
        }
    }

    var paper: NSColor {
        switch self {
        case .light: return Self.rgb(0xefece3)
        case .dark: return Self.rgb(0x14130f)
        case .system:
            return NSColor(name: nil) { appearance in
                appearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua
                    ? PaperTickets.dark.paper : PaperTickets.light.paper
            }
        }
    }

    static func ticket(dark: Bool) -> (border: NSColor, fill: NSColor) {
        dark ? (rgb(0x3b372e), rgb(0x1e1c17)) : (rgb(0xd9d3c3), rgb(0xfbfaf5))
    }

    private static func rgb(_ value: Int) -> NSColor {
        NSColor(srgbRed: CGFloat(value >> 16) / 255, green: CGFloat((value >> 8) & 255) / 255,
                blue: CGFloat(value & 255) / 255, alpha: 1)
    }
}
