import CoreText
import Foundation

/// The face headings are set in: Newsreader, as Mneme's desktop app sets
/// its own. Everything else is the system's font. The file is the family's
/// static 16 point SemiBold, unchanged, under the SIL Open Font License
/// (`Fonts/OFL.txt`, which ships beside it).
///
/// Newsreader draws Latin alone. A heading with a character it has not
/// (Greek, Cyrillic, an arrow, an emoji) is set whole in the system's serif,
/// so a line never changes face in the middle.
enum DisplayFace {
    /// The PostScript name the face is asked for by.
    static let name = "Newsreader16pt-SemiBold"

    static func draws(_ words: String) -> Bool {
        guard let letters else { return false }
        return words.unicodeScalars.allSatisfy { letters.contains($0) || CharacterSet.whitespacesAndNewlines.contains($0) }
    }

    /// The letters the face has, once it is registered for this process; nil
    /// where its file is missing. The app's Info.plist cannot name the file,
    /// since it is this framework's.
    private static let letters: CharacterSet? = {
        guard let url = Bundle(for: Marker.self).url(forResource: name, withExtension: "ttf"),
            let face = (CTFontManagerCreateFontDescriptorsFromURL(url as CFURL) as? [CTFontDescriptor])?.first
        else { return nil }
        // Refused where it is registered already, which is as good.
        CTFontManagerRegisterFontsForURL(url as CFURL, .process, nil)
        return CTFontCopyCharacterSet(CTFontCreateWithFontDescriptor(face, 0, nil)) as CharacterSet
    }()

    private final class Marker {}
}
