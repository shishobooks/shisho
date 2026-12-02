import Foundation

/// Where an EPUB CFI points, read only as far as putting two places in order
/// needs: each step's index, and the character offset after the last. It
/// reads and orders CFIs as foliate does (parse and compare in
/// app/libraries/foliate/epubcfi.js), so the app judges two places the way
/// its reader would lay them out. A range, such as the page a reader saved,
/// spans its start up to its end; a point spans itself.
struct CFISpan: Equatable, Sendable {
    struct Step: Equatable, Sendable {
        let index: Int
        var offset: Int?
    }

    /// A place: its steps, one list per indirection (`!`).
    typealias Path = [[Step]]

    let start: Path
    let end: Path

    init?(_ cfi: String) {
        let trimmed = cfi.trimmingCharacters(in: .whitespaces)
        guard trimmed.hasPrefix("epubcfi("), trimmed.hasSuffix(")") else { return nil }
        let chars = Array(trimmed.dropFirst("epubcfi(".count).dropLast())
        // A range is a parent, a start, and an end, split by commas.
        var sections: [Path] = [[[]]]
        var i = 0
        func digits(allowing extra: Set<Character> = []) -> String {
            var out = ""
            while i < chars.count, chars[i].isASCII, chars[i].isNumber || extra.contains(chars[i]) {
                out.append(chars[i])
                i += 1
            }
            return out
        }
        while i < chars.count {
            let char = chars[i]
            i += 1
            switch char {
            case "/":
                guard let index = Int(digits()) else { return nil }
                sections[sections.count - 1][sections[sections.count - 1].count - 1].append(Step(index: index))
            case ":":
                guard let offset = Int(digits()), !sections[sections.count - 1][sections[sections.count - 1].count - 1].isEmpty
                else { return nil }
                let part = sections[sections.count - 1].count - 1
                let step = sections[sections.count - 1][part].count - 1
                sections[sections.count - 1][part][step].offset = offset
            case "!":
                sections[sections.count - 1].append([])
            case ",":
                sections.append([[]])
            case "[":
                // An assertion (an id, text, or side), which says nothing of
                // where the place is. ^ escapes the character after it.
                while i < chars.count, chars[i] != "]" {
                    i += chars[i] == "^" ? 2 : 1
                }
                i += 1
            case "~":
                _ = digits(allowing: ["."])
            case "@":
                _ = digits(allowing: [".", ":"])
            default:
                return nil
            }
        }
        switch sections.count {
        case 1:
            guard !sections[0].allSatisfy(\.isEmpty) else { return nil }
            start = sections[0]
            end = sections[0]
        case 3:
            start = CFISpan.join(sections[0], sections[1])
            end = CFISpan.join(sections[0], sections[2])
        default:
            return nil
        }
    }

    /// A range's parent followed by its start or end, as foliate's collapse
    /// joins them: the last path of the one and the first of the other are
    /// one path.
    private static func join(_ parent: Path, _ rest: Path) -> Path {
        guard let last = parent.last, let first = rest.first else { return parent + rest }
        return parent.dropLast() + [last + first] + rest.dropFirst()
    }

    /// Orders two places, as foliate's compare does: by each step's index in
    /// turn, a shorter path first, then by the last step's offset. Negative
    /// when a comes first, zero when they're the same place.
    static func order(_ a: Path, _ b: Path) -> Int {
        for part in 0..<max(a.count, b.count) {
            let p = part < a.count ? a[part] : []
            let q = part < b.count ? b[part] : []
            let last = max(p.count, q.count) - 1
            guard last >= 0 else { continue }
            for step in 0...last {
                guard step < p.count else { return -1 }
                guard step < q.count else { return 1 }
                let x = p[step]
                let y = q[step]
                if x.index != y.index { return x.index < y.index ? -1 : 1 }
                if step == last, let xOffset = x.offset, let yOffset = y.offset, xOffset != yOffset {
                    return xOffset < yOffset ? -1 : 1
                }
            }
        }
        return 0
    }

    /// Whether the place point is in this span: from its start up to its
    /// end in the text, since a page ends where the next starts, or at a
    /// point span's place. An end at an element, as foliate ends a page at
    /// a picture that shows whole, takes the element in.
    func contains(_ point: Path) -> Bool {
        guard CFISpan.order(start, point) <= 0 else { return false }
        let toEnd = CFISpan.order(point, end)
        if start == end { return toEnd == 0 }
        return toEnd < 0 || (toEnd == 0 && end.last?.last?.offset == nil)
    }

    /// Whether either starts within the other: a place on a page a reader
    /// saved, or two pages that share some of the text.
    func overlaps(_ other: CFISpan) -> Bool {
        contains(other.start) || other.contains(start)
    }
}
