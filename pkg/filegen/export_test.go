package filegen

// Test helpers for the filegen_test package, which the conformance suite
// needs because filegentest imports filegen.
var (
	WriteTestPDFWithContent = writeTestPDFWithContent
	RunEPUBCheck            = runEPUBCheck
)
