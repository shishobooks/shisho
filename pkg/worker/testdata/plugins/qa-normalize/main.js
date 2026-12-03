// A test plugin for input converters that keep the File Type. It writes a
// line for every call to calls.log in its data directory, so tests can
// count the calls.
var plugin = (function () {
  var suffix = " (normalized)";

  function baseName(path) {
    var name = path.substring(path.lastIndexOf("/") + 1);
    var dot = name.lastIndexOf(".");
    return dot > 0 ? name.substring(0, dot) : name;
  }

  function logCall(sourcePath) {
    shisho.log.info("qa-normalize called for " + sourcePath);
    var logPath = shisho.dataDir + "/calls.log";
    var previous = shisho.fs.exists(logPath)
      ? shisho.fs.readTextFile(logPath)
      : "";
    shisho.fs.writeTextFile(logPath, previous + sourcePath + "\n");
  }

  return {
    inputConverter: {
      convert: function (ctx) {
        logCall(ctx.sourcePath);
        var name = baseName(ctx.sourcePath);
        if (
          name.length >= suffix.length &&
          name.lastIndexOf(suffix) === name.length - suffix.length
        ) {
          return { success: false };
        }
        var targetPath = ctx.targetDir + "/" + name + suffix + ".epub";
        shisho.fs.writeFile(targetPath, shisho.fs.readFile(ctx.sourcePath));
        return { success: true, targetPath: targetPath };
      },
    },
  };
})();
