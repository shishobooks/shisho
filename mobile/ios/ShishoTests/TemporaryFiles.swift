import XCTest
@testable import Shisho

/// Temp folders a test makes, deleted when it ends, along with the databases
/// in them, closed first so their -wal and -shm files go too.
extension XCTestCase {
    /// A new empty folder, deleted when the test ends.
    func temporaryFolder() throws -> URL {
        let folder = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: folder, withIntermediateDirectories: true)
        addTeardownBlock {
            // The test may have deleted it itself.
            if FileManager.default.fileExists(atPath: folder.path) {
                try FileManager.default.removeItem(at: folder)
            }
        }
        return folder
    }

    /// Where a database goes, in a new folder deleted when the test ends.
    func temporaryDatabasePath() throws -> String {
        try temporaryFolder().appendingPathComponent("catalog.sqlite").path
    }

    /// A catalog, in a new folder unless given a path, closed when the test
    /// ends, before its folder is deleted: teardown blocks run last first.
    /// One the test let go of, as a relaunch does, closed then.
    func temporaryStore(path: String? = nil) throws -> CatalogStore {
        let store = try CatalogStore(path: path ?? temporaryDatabasePath())
        addTeardownBlock { [weak store] in try store?.pool.close() }
        return store
    }
}
