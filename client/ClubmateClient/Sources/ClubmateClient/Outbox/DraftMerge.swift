import ClubmateProtocol

public enum DraftMerge {
    public static func merge(base: [String: JSONValue], mine: [String: JSONValue], theirs: [String: JSONValue]) -> (values: [String: JSONValue], conflicts: Set<String>) {
        var values = theirs
        var conflicts: Set<String> = []
        for (field, value) in mine where value != base[field] {
            values[field] = value
            if let other = theirs[field], other != base[field], other != value { conflicts.insert(field) }
        }
        return (values, conflicts)
    }
}
