# Using Plugins

Plugins extend Shisho with file conversion, file parsing, and metadata lookup. This page covers installing and managing plugins. To create one, start with [Developing Plugins](./development.md).

## Open the Plugin Manager

Go to **Administration > Plugins**. The page has two tabs:

- **Installed** lists plugins already on this Shisho server, their versions, capabilities, status, source repository, and available updates.
- **Discover** fetches the current indexes from configured repositories. Use search, capability, and source filters to find a plugin. Until a metadata enricher is installed, users with Config Write also see **Recommended for your library**: the official metadata enrichers that suit your libraries' books, as [Setup recommends them](../getting-started.md#add-plugins).

When a scan finds files Shisho can't open that an official plugin can, such as CBRs or CBZs that are really RAR archives, the library's page tells users with Config Read and Config Write how many there are and links to the plugin. Dismissing a notice hides it only for you, and only in that library.

Viewing this page, including installed plugins, their settings, and the Discover tab, requires the Config Read permission. Installing, updating, configuring, reordering, and removing plugins, and managing repositories, require Config Write. Manual book identification requires Books Write and access to the relevant library.

## Install a Plugin

1. Open **Discover**.
2. Select a plugin to review its description, version history, compatibility, homepage, and declared capabilities.
3. Select **Install**.
4. Review the capabilities in the confirmation dialog. For a converter whose copies can replace the originals, the dialog also offers [Delete originals after converting](#delete-originals-after-converting). Leave it unticked to keep the originals: deleted originals can't be recovered, so back them up before ticking it. Then select **Install Plugin**.

An incompatible plugin version cannot be installed.

A converter or file parser opens files only as they are scanned. After you install one, Shisho offers to scan your libraries now, or those files come in with the next scan. The offer, like the one for metadata enrichers below, goes only to users with Jobs Read, Jobs Write, and access to every library.

A metadata enricher runs on books as they are scanned, and a normal scan skips files that haven't changed. After you install one while any library has books, Shisho offers to enrich your existing books with only that plugin; see [Scanning a Library for New Metadata](../libraries.md#scanning-a-library-for-new-metadata).

:::warning[Install only plugins you trust]
A plugin executes code on the Shisho server. The sandbox limits access, but capabilities can grant network access, broad filesystem access, FFmpeg access, or specific executable commands. The installation dialog shows capabilities supplied by the repository publisher; Shisho does not verify that this preview matches the downloaded plugin manifest. A SHA256 checksum confirms that the downloaded bytes match the repository index, not that the code, publisher, or preview is trustworthy. Review the publisher, homepage, source, and requested capabilities before installing.
:::

## Understand Statuses

| Status | Meaning |
|--------|---------|
| No badge | The plugin is active and loaded. |
| **Disabled** | The plugin is installed but its **Enabled** switch is off. |
| **Error** | The plugin failed to load. Open it to see the load error. |
| **Incompatible** | Its `minShishoVersion` requires a newer Shisho version. |

The status controls whether the plugin is loaded at all. Hook modes, described below, control when each loaded hook runs, so an enabled plugin can still have a hook set to **Never**.

## Configure a Plugin

Select an installed plugin to open its detail page. The page can show:

- **Configuration** fields declared by the plugin, including secret fields, whose saved values stay hidden. To remove a saved secret, select **Clear saved value**, then **Save**.
- **Metadata Fields** for an enricher, which globally control which declared fields it may set. Series and Series Number share one **Series and Number** switch. Turning a field off doesn't let another enricher fill it: when this enricher's result is the one a scan uses, that field keeps the file's own value.
- **Confidence threshold**, which overrides the server's confidence threshold for that enricher
- **Delete originals after converting**, for a converter whose copies can replace the files they are made from (see below)

Select **Save** after changing configuration or global metadata field controls. The default confidence threshold is configured with `enrichment_confidence_threshold`; see [Configuration](../configuration.md).

### Delete Originals After Converting

A converter keeps each original beside the copy it makes, so a converted file takes up its space twice. If the plugin says its copies can replace the originals, as the CBR Converter does, its detail page has a **Delete originals after converting** switch, off by default. It takes effect immediately, with no **Save**. Setup and the install dialog also offer it.

:::danger[Deleting originals is permanent]
Shisho deletes originals from disk. They don't go to a trash folder and can't be recovered, so back up any you may want again before turning this on.
:::

When it is on, Shisho deletes an original once its copy has been imported as a book's file, during the scan or as soon as the file watcher imports the copy, and the original no longer appears in that book's supplements. Turning it on also covers files converted earlier: Shisho shows how many originals the next scan will delete and asks you to confirm.

Shisho deletes an original only if Shisho itself put the copy in the folder, neither file has changed since, the copy was imported, and the plugin is enabled for that library. So it keeps an original when either file was changed or replaced, when the copy is gone or failed to import, while the plugin is disabled or set to **Never** for that library, while the installed version of the plugin doesn't say its copies can replace the originals, and when the original is itself a book's main file or audiobook track.

The scan's job log names each original it deletes; the file watcher's deletions go to the server log. One Shisho can't delete, for example in a read-only folder, is a warning in the log; both files stay, and the next scan tries again.

## Set Global Order and Modes

From **Administration > Plugins**, select the gear button labeled **Advanced plugin settings**, then open **Order**.

1. Choose a **Hook Type**.
2. Use the up and down arrow buttons to set execution order.
3. Choose when each hook runs:
   - **For every new file** runs during automatic processing and is also available for manual identification.
   - **Only when manually identifying** skips automatic processing but remains available for manual identification. This choice is available only for metadata enrichers.
   - **Never** makes that hook inactive.
4. Select **Save Order**.

For metadata enrichment, a scan fills each file from one enricher's result, and the order breaks ties between equally confident results. Changing the order or a threshold doesn't replace values on books already in the library; use **Refresh all metadata** on a book to apply it. See [Metadata Source Priority](../metadata.md#metadata-source-priority).

## Customize a Library

A library can override global hook order and modes. Open the library settings described in [Libraries](../libraries.md), find **Plugin Order**, choose a hook type, and select **Customize**. Use the mode selector and arrow buttons, then **Save**. **Reset to Default** restores the global order and modes for that hook type. Enricher **Metadata Fields** stay global; a library cannot override them.

## Update or Uninstall a Plugin

When a repository reports a newer compatible version, the **Installed** tab shows an update badge and an **Update** action. Updating loads the new version without a server restart.

If the download is not a valid plugin package, or the new version fails to load, the update shows an error and the installed version keeps running. A disabled plugin stays disabled after an update. A plugin with the **Error** or **Incompatible** status becomes active when its new version loads.

To remove a plugin, open its detail page and select **Uninstall** in **Danger zone**. This removes the installed plugin files and saved plugin configuration, including its entries in every library's plugin order. Persistent files under `plugin_data_dir` remain unless the plugin removes them during its `onUninstalling` callback. An error in that callback does not block uninstalling.

## Manage Repositories

Open **Advanced plugin settings > Repositories**.

### Add a Repository

Enter both:

- **Repository URL**: the `https://` URL of the repository's `repository.json`, on any host, including a forge on your own network
- **Scope**: the namespace expected in that repository's `repository.json`

The entered scope must match the `scope` in the repository index. A scope identifies both the repository and its plugins, so it must not collide with another configured repository.

Adding a repository trusts its host, because Shisho installs the plugins its index lists from that host. A forge whose certificate comes from a private certificate authority works only when the Shisho server trusts that authority, for example by adding it to the container's system certificate store. Publishers can find the host rules in [Publishing Plugins](./publishing.md#host-the-repository-index).

### Sync and Discover

**Discover** fetches repository indexes live, so it does not need **Sync**. **Sync** records the repository's name and fetch status, then refreshes update indicators for its installed plugins.

The official Shisho repository cannot be removed. Removing a non-official repository leaves its installed plugins in place and working, but removes their source for repository updates and discovery.

For repository authors, see [Publishing Plugins](./publishing.md).

## Troubleshooting

- **Nothing appears in Discover:** Check the repository URL, scope, and **Sync error** in **Advanced plugin settings > Repositories**.
- **A version is missing from Discover:** Sync the repository in **Advanced plugin settings > Repositories**. Shisho skips a version whose ZIP isn't where [Host the ZIP](./publishing.md#host-the-zip) requires, and the sync names each one. That is a problem in the publisher's release, not your server.
- **Install fails:** Confirm the version is compatible. A SHA256 mismatch is a problem in the publisher's release, not your server. Installing also refuses a local plugin whose directory already exists under `plugin_dir`; use **Scan for Local Plugins** to add it. A repository plugin's directory left from an earlier install, such as after resetting the database, is replaced.
- **Plugin shows Error:** Open the plugin and read **Plugin failed to load**. Common causes are invalid `manifest.json`, missing `main.js`, invalid JavaScript, an undeclared hook capability, or an invalid enricher field.
- **Plugin does not run:** Check the global **Enabled** switch, the hook's mode and order, any library-specific order customization, the enricher's global **Metadata Fields**, and required plugin configuration.
- **Local changes do not appear:** Local reload is available only for active plugins with scope `local`. See [Developing Plugins](./development.md#test-in-shisho).
- **Need server evidence:** Use plugin-tagged application logs and relevant job logs. See [Troubleshooting](../troubleshooting.md).
