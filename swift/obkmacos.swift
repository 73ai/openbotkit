import Contacts
import Foundation

// MARK: - JSON Output Helpers

func jsonOutput(_ dict: [String: Any]) {
    guard let data = try? JSONSerialization.data(withJSONObject: dict, options: [.sortedKeys]),
          let str = String(data: data, encoding: .utf8) else {
        print("{\"error\":\"json encoding failed\",\"code\":\"internal\"}")
        return
    }
    print(str)
}

func errorOutput(_ message: String, code: String) {
    jsonOutput(["error": message, "code": code])
}

// MARK: - Contacts

func fetchContacts() {
    let store = CNContactStore()

    switch CNContactStore.authorizationStatus(for: .contacts) {
    case .authorized:
        break
    case .notDetermined:
        let semaphore = DispatchSemaphore(value: 0)
        var granted = false
        store.requestAccess(for: .contacts) { g, _ in
            granted = g
            semaphore.signal()
        }
        semaphore.wait()
        if !granted {
            errorOutput("Contacts access denied. Grant in System Settings > Privacy & Security > Contacts.", code: "permission_denied")
            Foundation.exit(1)
        }
    default:
        errorOutput("Contacts access denied. Grant in System Settings > Privacy & Security > Contacts.", code: "permission_denied")
        Foundation.exit(1)
    }

    let keys: [CNKeyDescriptor] = [
        CNContactGivenNameKey as CNKeyDescriptor,
        CNContactFamilyNameKey as CNKeyDescriptor,
        CNContactNicknameKey as CNKeyDescriptor,
        CNContactPhoneNumbersKey as CNKeyDescriptor,
        CNContactEmailAddressesKey as CNKeyDescriptor,
    ]

    var contacts: [[String: Any]] = []
    let request = CNContactFetchRequest(keysToFetch: keys)

    do {
        try store.enumerateContacts(with: request) { contact, _ in
            var phones: [String] = []
            for phone in contact.phoneNumbers {
                phones.append(phone.value.stringValue)
            }
            var emails: [String] = []
            for email in contact.emailAddresses {
                emails.append(email.value as String)
            }
            contacts.append([
                "firstName": contact.givenName,
                "lastName": contact.familyName,
                "nickname": contact.nickname,
                "phones": phones,
                "emails": emails,
            ])
        }
    } catch {
        errorOutput("Failed to fetch contacts: \(error.localizedDescription)", code: "fetch_failed")
        Foundation.exit(1)
    }

    jsonOutput(["contacts": contacts])
}

// MARK: - Notes

func runNotesScript(_ source: String) -> NSAppleEventDescriptor {
    guard let script = NSAppleScript(source: source) else {
        errorOutput("Failed to create Notes AppleScript", code: "internal")
        Foundation.exit(1)
    }
    var failure: NSDictionary?
    let result = script.executeAndReturnError(&failure)
    if let failure {
        errorOutput((failure[NSAppleScript.errorMessage] as? String) ?? "Notes access denied.", code: "permission_denied")
        Foundation.exit(1)
    }
    return result
}

func items(_ list: NSAppleEventDescriptor?) -> [NSAppleEventDescriptor] {
    guard let list, list.numberOfItems > 0 else { return [] }
    return (1...list.numberOfItems).compactMap { list.atIndex($0) }
}

func trimmed(_ value: NSAppleEventDescriptor?) -> String {
    (value?.stringValue ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
}

func fetchNotes(withBodies: Bool) {
    let columns = items(runNotesScript("""
    tell application "Notes"
        return {id of every note, name of every note, modification date of every note, creation date of every note, password protected of every note\(withBodies ? ", plaintext of every note" : "")}
    end tell
    """)).map(items)
    let folderRows = items(runNotesScript("""
    tell application "Notes"
        set output to {}
        repeat with f in every folder
            set parentID to ""
            set acctName to ""
            try
                if class of container of f is folder then set parentID to id of container of f
            end try
            try
                set acctName to name of container of f
            end try
            set end of output to {id of f, name of f, parentID, acctName, id of notes of f}
        end repeat
        return output
    end tell
    """)).map(items)

    guard let ids = columns.first, columns.allSatisfy({ $0.count == ids.count }) else {
        errorOutput("Notes changed while they were read", code: "changed_during_read")
        Foundation.exit(1)
    }

    let iso = ISO8601DateFormatter()
    let notes: [[String: Any]] = ids.indices.map { i in
        var note: [String: Any] = [
            "id": trimmed(ids[i]),
            "title": trimmed(columns[1][i]),
            "modifiedAt": iso.string(from: columns[2][i].dateValue ?? Date(timeIntervalSince1970: 0)),
            "createdAt": iso.string(from: columns[3][i].dateValue ?? Date(timeIntervalSince1970: 0)),
            "passwordProtected": columns[4][i].booleanValue,
        ]
        if withBodies { note["body"] = trimmed(columns[5][i]) }
        return note
    }
    let folders: [[String: Any]] = folderRows.filter { $0.count == 5 }.map { row in
        [
            "id": trimmed(row[0]),
            "name": trimmed(row[1]),
            "parentId": trimmed(row[2]),
            "account": trimmed(row[3]),
            "noteIds": items(row[4]).map(trimmed),
        ]
    }
    jsonOutput(["notes": notes, "folders": folders])
}

func fetchNoteBodies(_ ids: [String]) {
    let quoted = ids.map {
        "\"" + $0.replacingOccurrences(of: "\\", with: "\\\\").replacingOccurrences(of: "\"", with: "\\\"") + "\""
    }
    let rows = items(runNotesScript("""
    tell application "Notes"
        set output to {}
        repeat with noteID in {\(quoted.joined(separator: ", "))}
            try
                set end of output to {noteID as text, plaintext of note id (noteID as text)}
            end try
        end repeat
        return output
    end tell
    """)).map(items)
    var bodies: [String: String] = [:]
    for row in rows where row.count == 2 { bodies[trimmed(row[0])] = trimmed(row[1]) }
    jsonOutput(["bodies": bodies])
}

// MARK: - Check Permissions

func checkPermissions() {
    var result: [String: String] = [:]

    // Check Contacts
    let contactsStatus = CNContactStore.authorizationStatus(for: .contacts)
    switch contactsStatus {
    case .authorized:
        result["contacts"] = "authorized"
    case .denied:
        result["contacts"] = "denied"
    case .restricted:
        result["contacts"] = "restricted"
    case .notDetermined:
        result["contacts"] = "not_determined"
    @unknown default:
        result["contacts"] = "unknown"
    }

    // Check Notes — try running a trivial AppleScript
    guard let notesAS = NSAppleScript(source: "tell application \"Notes\" to count of notes") else {
        result["notes"] = "unknown"
        jsonOutput(result)
        return
    }
    var notesErr: NSDictionary?
    _ = notesAS.executeAndReturnError(&notesErr)
    result["notes"] = notesErr == nil ? "authorized" : "denied"

    jsonOutput(result)
}

// MARK: - Main

let args = CommandLine.arguments
guard args.count >= 2 else {
    errorOutput("Usage: obkmacos <contacts|notes|notes-index|note-bodies ID...|check>", code: "usage")
    Foundation.exit(1)
}

switch args[1] {
case "contacts":
    fetchContacts()
case "notes":
    fetchNotes(withBodies: true)
case "notes-index":
    fetchNotes(withBodies: false)
case "note-bodies":
    fetchNoteBodies(Array(args.dropFirst(2)))
case "check":
    checkPermissions()
default:
    errorOutput("Unknown command: \(args[1]). Use: contacts, notes, notes-index, note-bodies, check", code: "usage")
    Foundation.exit(1)
}
