var plugin = (function () {
  var reasons = {
    password_protected: "It needs a password.",
    multi_part: "It is split into parts.",
    damaged: "It is damaged.",
    unsupported_format: "It isn't an archive.",
  };
  function logCall(path) {
    var logPath = shisho.dataDir + "/calls.log";
    var previous = shisho.fs.exists(logPath)
      ? shisho.fs.readTextFile(logPath)
      : "";
    shisho.fs.writeTextFile(logPath, previous + path + "\n");
  }
  return {
    inputConverter: {
      convert: function (ctx) {
        logCall(ctx.sourcePath);
        var name = ctx.sourcePath.substring(
          ctx.sourcePath.lastIndexOf("/") + 1,
        );
        var dot = name.lastIndexOf(".");
        var base = name.substring(0, dot);
        var ext = name.substring(dot + 1).toLowerCase();
        var zip =
          shisho.fs.detectMimeType(ctx.sourcePath) === "application/zip";
        if (ext === "cbz" && zip) {
          return { success: false, nothingToDo: true };
        }
        var pages = shisho.fs.tempDir() + "/pages";
        try {
          shisho.archive.extract(ctx.sourcePath, pages);
        } catch (e) {
          return { success: false, reason: reasons[e.code] || e.message };
        }
        var targetPath =
          ctx.targetDir +
          "/" +
          base +
          (ext === "cbz" ? " (converted)" : "") +
          ".cbz";
        shisho.archive.createZip(pages, targetPath);
        return { success: true, targetPath: targetPath };
      },
    },
  };
})();
