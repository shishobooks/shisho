// A test plugin for input converters. It writes a line for every call to
// calls.log in its data directory, so tests can count the calls.
var plugin = (function () {
  function baseName(path) {
    var name = path.substring(path.lastIndexOf("/") + 1);
    var dot = name.lastIndexOf(".");
    return dot > 0 ? name.substring(0, dot) : name;
  }

  function logCall(sourcePath) {
    shisho.log.info("qa-wrap called for " + sourcePath);
    var logPath = shisho.dataDir + "/calls.log";
    var previous = shisho.fs.exists(logPath)
      ? shisho.fs.readTextFile(logPath)
      : "";
    shisho.fs.writeTextFile(logPath, previous + sourcePath + "\n");
  }

  function escapeXML(text) {
    return text
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;");
  }

  return {
    inputConverter: {
      convert: function (ctx) {
        logCall(ctx.sourcePath);
        var text = shisho.fs.readTextFile(ctx.sourcePath);
        if (text.indexOf("skip") === 0) {
          shisho.log.info(
            "qa-wrap declines " +
              ctx.sourcePath +
              ": the file starts with skip",
          );
          return { success: false };
        }
        if (text.indexOf("fail") === 0) {
          throw new Error("qa-wrap: the file starts with fail");
        }

        // createZip adds entries in name order. Starting with Chapter.xhtml
        // keeps META-INF/ from being the first entry, which reads as a Java
        // archive to content sniffing.
        var title = baseName(ctx.sourcePath);
        var dir = shisho.fs.tempDir() + "/book";
        shisho.fs.mkdir(dir + "/META-INF");
        shisho.fs.writeTextFile(dir + "/mimetype", "application/epub+zip");
        shisho.fs.writeTextFile(
          dir + "/META-INF/container.xml",
          '<?xml version="1.0"?>\n' +
            '<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">\n' +
            '  <rootfiles><rootfile full-path="content.opf" media-type="application/oebps-package+xml"/></rootfiles>\n' +
            "</container>\n",
        );
        shisho.fs.writeTextFile(
          dir + "/content.opf",
          '<?xml version="1.0" encoding="UTF-8"?>\n' +
            '<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="id">\n' +
            '  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">\n' +
            '    <dc:identifier id="id">qa-wrap-' +
            escapeXML(title) +
            "</dc:identifier>\n" +
            "    <dc:title>" +
            escapeXML(title) +
            "</dc:title>\n" +
            "    <dc:language>en</dc:language>\n" +
            "  </metadata>\n" +
            '  <manifest><item id="text" href="Chapter.xhtml" media-type="application/xhtml+xml"/></manifest>\n' +
            '  <spine><itemref idref="text"/></spine>\n' +
            "</package>\n",
        );
        shisho.fs.writeTextFile(
          dir + "/Chapter.xhtml",
          '<?xml version="1.0" encoding="UTF-8"?>\n' +
            '<html xmlns="http://www.w3.org/1999/xhtml"><head><title>' +
            escapeXML(title) +
            "</title></head><body><p>" +
            escapeXML(text) +
            "</p></body></html>\n",
        );

        var extension = shisho.config.get("outputExtension") || "epub";
        var targetPath = ctx.targetDir + "/" + title + "." + extension;
        shisho.archive.createZip(dir, targetPath);
        return { success: true, targetPath: targetPath };
      },
    },
  };
})();
