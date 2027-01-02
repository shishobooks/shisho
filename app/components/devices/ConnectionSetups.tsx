import { CircleCheck, CircleDashed } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";

import HiddenFolderHelp from "@/components/devices/HiddenFolderHelp";
import CopyField from "@/components/library/CopyField";
import LoopbackNote from "@/components/library/LoopbackNote";
import { Button } from "@/components/ui/button";
import { DOCS_URL } from "@/constants/docs";
import {
  useClearKoboSync,
  useGenerateDeviceShortUrl,
} from "@/hooks/queries/devices";
import { useAuth } from "@/hooks/useAuth";
import { toastRequestError } from "@/libraries/api";
import {
  DeviceTypeCrossInk,
  DeviceTypeCrossPoint,
  DeviceTypeKindle,
  type DeviceResponse,
  type DeviceShortURL,
} from "@/types/generated/devices";
import {
  DEVICE_TYPE_LABELS,
  eReaderBrowserURL,
  isCrossPointFamily,
  koboSyncURL,
  koreaderSyncURL,
  opdsCatalogURL,
  shortURL,
} from "@/utils/devices";
import { formatDateTime } from "@/utils/format";

/**
 * LoopbackWarning says, while the page is open at localhost or another
 * loopback address, that a device can't reach the URLs the setup steps give.
 */
export const LoopbackWarning = () => (
  <LoopbackNote>
    {(host) => (
      <>
        Your device can&apos;t reach {host}. Open Shisho at the address your
        devices use and set up the device from there.
      </>
    )}
  </LoopbackNote>
);

const Code = ({ children }: { children: React.ReactNode }) => (
  <code className="break-all rounded bg-muted px-1">{children}</code>
);

/** The link to a method's troubleshooting docs. */
export const NotWorkingLink = ({
  href,
  children,
}: {
  href: string;
  children: React.ReactNode;
}) => (
  <a
    className="underline underline-offset-2 hover:text-foreground"
    href={href}
    rel="noopener noreferrer"
    target="_blank"
  >
    {children}
  </a>
);

export const KoboSyncSetup = ({ device }: { device: DeviceResponse }) => {
  const clearKoboSync = useClearKoboSync();

  const handleResetSync = async () => {
    try {
      await clearKoboSync.mutateAsync(device.id);
      toast.success("Sync history cleared. The next sync is a fresh sync.");
    } catch (error) {
      toastRequestError(error, "Failed to clear sync history");
    }
  };

  return (
    <div className="space-y-4">
      <CopyField
        label="Kobo sync URL"
        url
        value={koboSyncURL(device.credential)}
      />
      <ol
        aria-label="Kobo sync setup"
        className="list-decimal space-y-1 pl-5 text-sm text-muted-foreground"
      >
        <li>Connect your Kobo to your computer with USB.</li>
        <li>
          On the Kobo&apos;s drive, open the <Code>.kobo</Code> folder.
          It&apos;s hidden. <HiddenFolderHelp />
        </li>
        <li>
          Open <Code>Kobo/Kobo eReader.conf</Code> in a text editor.
        </li>
        <li>
          Find <Code>api_endpoint=https://storeapi.kobo.com</Code> and replace
          the URL with the one above.
        </li>
        <li>
          Delete the <Code>image_host</Code>, <Code>image_url_template</Code>,
          and <Code>image_url_quality_template</Code> lines if they are there,
          so covers load from Shisho.
        </li>
        <li>Save the file, eject the Kobo, and sync.</li>
      </ol>
      <p className="text-sm text-muted-foreground">
        Not working? See{" "}
        <NotWorkingLink href={`${DOCS_URL}/kobo-sync#troubleshooting`}>
          Kobo sync troubleshooting
        </NotWorkingLink>
        .
      </p>
      {/* Only a Kobo that has synced has a history to clear. */}
      {device.last_accessed_at && (
        <div className="flex flex-wrap items-center justify-between gap-3">
          <p className="text-sm text-muted-foreground">
            Clear the sync history to send everything again on the next sync.
          </p>
          <Button
            disabled={clearKoboSync.isPending}
            onClick={handleResetSync}
            size="sm"
            variant="outline"
          >
            {clearKoboSync.isPending ? "Resetting..." : "Reset Sync"}
          </Button>
        </div>
      )}
    </div>
  );
};

export const EReaderBrowserSetup = ({ device }: { device: DeviceResponse }) => {
  const generateShortUrl = useGenerateDeviceShortUrl();
  const [short, setShort] = useState<DeviceShortURL | null>(null);

  const handleGenerate = async () => {
    try {
      setShort(await generateShortUrl.mutateAsync(device.id));
    } catch (error) {
      toastRequestError(error, "Failed to generate setup URL");
    }
  };

  return (
    <div className="space-y-4">
      <ol
        aria-label="eReader browser setup"
        className="list-decimal space-y-3 pl-5 text-sm text-muted-foreground"
      >
        <li className="space-y-3">
          <p>Get a setup URL. It&apos;s short, so it&apos;s easy to type.</p>
          {short && (
            <>
              <CopyField
                label="Setup URL"
                url
                value={shortURL(short.short_code)}
              />
              <p>
                It expires in 30 minutes, or when you get a new one. The page it
                opens keeps working.
              </p>
            </>
          )}
          <Button
            disabled={generateShortUrl.isPending}
            onClick={handleGenerate}
            size="sm"
            variant={short ? "outline" : "default"}
          >
            {generateShortUrl.isPending
              ? "Generating..."
              : short
                ? "Get New Setup URL"
                : "Get Setup URL"}
          </Button>
        </li>
        <li>
          Open the{" "}
          {device.device_type === DeviceTypeKindle ? "Kindle" : "e-reader"}
          &apos;s web browser and go to the setup URL.
        </li>
        <li>Bookmark the page it opens, to come back to your books.</li>
      </ol>
      <div className="space-y-2">
        <p className="text-sm font-medium">Or bookmark this URL</p>
        <CopyField
          label="eReader browser URL"
          url
          value={eReaderBrowserURL(device.credential)}
        />
      </div>
    </div>
  );
};

export const OPDSSetup = ({ device }: { device: DeviceResponse }) => {
  const { user } = useAuth();
  return (
    <div className="space-y-4">
      <ol
        aria-label="OPDS setup"
        className="list-decimal space-y-1 pl-5 text-sm text-muted-foreground"
      >
        <li>
          In the reading app, add an OPDS catalog. Some apps call it a library,
          a server, or a feed.
        </li>
        <li>Enter this URL, your username, and this Device&apos;s password.</li>
      </ol>
      <CopyField label="OPDS URL" url value={opdsCatalogURL()} />
      {user && <CopyField label="Username" value={user.username} />}
      <CopyField label="Password" value={device.credential} />
      <p className="text-sm text-muted-foreground">
        Your account password signs in too, but then the app gets books the way
        your default Delivery Rules say, not this Device&apos;s.
      </p>
    </div>
  );
};

export const KOReaderSyncSetup = ({ device }: { device: DeviceResponse }) => {
  const { user } = useAuth();
  return (
    <div className="space-y-4">
      <CopyField label="Custom sync server" url value={koreaderSyncURL()} />
      {user && <CopyField label="Sync username" value={user.username} />}
      <CopyField label="Sync password" value={device.credential} />
      <ol
        aria-label="KOReader progress sync setup"
        className="list-decimal space-y-1 pl-5 text-sm text-muted-foreground"
      >
        <li>
          Open any book in KOReader, go to Tools &gt; Progress sync &gt; Custom
          sync server, and enter the server above.
        </li>
        <li>
          Choose Register / Login, enter the username and password above, and
          tap Login. Register doesn&apos;t work here: this Device is your
          account.
        </li>
        <li>
          Turn on Automatically keep documents in sync, so your position syncs
          when a book opens or closes and when the device sleeps or wakes.
          KOReader turns on Wi-Fi to sync, which uses some battery. On an
          e-reader, first set Settings &gt; Network &gt; Action when Wi-Fi is
          off to Turn on.
        </li>
        <li>Keep Document matching method on Binary, the default.</li>
      </ol>
      <p className="text-sm text-muted-foreground">
        This is a one-time setup: it applies to every book in KOReader. See the{" "}
        <NotWorkingLink href={`${DOCS_URL}/koreader`}>
          KOReader setup guide
        </NotWorkingLink>{" "}
        for which books sync and how positions move between readers.
      </p>
    </div>
  );
};

// CrossPoint and CrossInk keep the OPDS server and the sync server in
// separate settings, with the same username and password, and lay those
// settings out differently. Each setup lists the Device's firmware's steps,
// in the order its screens show them.

const stepsClass = "list-decimal space-y-1 pl-5 text-sm text-muted-foreground";

// OPDSBrowserStatus says whether the reader's OPDS Browser has signed in
// yet, which opening it does, as SyncServerStatus does for the sync server.
const OPDSBrowserStatus = ({ device }: { device: DeviceResponse }) => (
  <p className="flex items-center gap-2 text-sm" data-testid="opds-status">
    {device.opds_last_connected_at ? (
      <>
        <CircleCheck
          aria-hidden="true"
          className="h-4 w-4 shrink-0 text-primary"
        />
        Last connected through the OPDS Browser{" "}
        {formatDateTime(device.opds_last_connected_at)}.
      </>
    ) : (
      <>
        <CircleDashed
          aria-hidden="true"
          className="h-4 w-4 shrink-0 text-muted-foreground"
        />
        The OPDS Browser hasn&apos;t connected yet. Open it on the reader.
      </>
    )}
  </p>
);

export const CrossPointOPDSSetup = ({ device }: { device: DeviceResponse }) => {
  const { user } = useAuth();
  const firmware = device.device_type;
  return (
    <div className="space-y-4">
      <CopyField label="OPDS Server URL" url value={opdsCatalogURL()} />
      {user && <CopyField label="Username" value={user.username} />}
      <CopyField label="Password" value={device.credential} />
      {firmware === DeviceTypeCrossPoint && (
        <ol
          aria-label={`${DEVICE_TYPE_LABELS[firmware]} OPDS setup`}
          className={stepsClass}
        >
          <li>
            Go to Settings &gt; Connectivity &gt; OPDS Servers and choose Add
            Server.
          </li>
          <li>
            Enter a Server Name, such as Shisho, then the OPDS Server URL,
            username, and password above. Each one saves when you confirm it.
          </li>
          <li>
            On the Home screen, open OPDS Browser, choose Shisho if it asks, and
            download a book. Your books come as EPUB, the only format these
            readers open.
          </li>
        </ol>
      )}
      {firmware === DeviceTypeCrossInk && (
        <ol
          aria-label={`${DEVICE_TYPE_LABELS[firmware]} OPDS setup`}
          className={stepsClass}
        >
          <li>
            Go to Settings &gt; System &gt; OPDS Servers and choose Add Server.
          </li>
          <li>
            Enter a Server Name, such as Shisho, then the OPDS Server URL,
            username, and password above. Each one saves when you confirm it,
            and the rest can stay as they are.
          </li>
          <li>
            From the Home screen, go to File Transfer &gt; OPDS Browser, choose
            Shisho if it asks, and download a book. Your books come as EPUB, the
            only format these readers open.
          </li>
        </ol>
      )}
      <OPDSBrowserStatus device={device} />
    </div>
  );
};

// SyncServerStatus says whether the reader's sync server has signed in
// yet, which Authenticate does, so the owner knows it took.
const SyncServerStatus = ({ device }: { device: DeviceResponse }) => (
  <p className="flex items-center gap-2 text-sm" data-testid="sync-status">
    {device.sync_last_connected_at ? (
      <>
        <CircleCheck
          aria-hidden="true"
          className="h-4 w-4 shrink-0 text-primary"
        />
        Last connected through the sync server{" "}
        {formatDateTime(device.sync_last_connected_at)}.
      </>
    ) : (
      <>
        <CircleDashed
          aria-hidden="true"
          className="h-4 w-4 shrink-0 text-muted-foreground"
        />
        The sync server hasn&apos;t connected yet. Choose Authenticate on the
        reader.
      </>
    )}
  </p>
);

type Firmware = typeof DeviceTypeCrossPoint | typeof DeviceTypeCrossInk;

// Each firmware's sync steps in its screen's order, split after Authenticate,
// which signs the sync server in. Settings can come after it, as CrossInk's
// Sync Options do, so once it has signed in the Connect a device flow keeps
// the steps after it in view (CrossPointSyncFinish).
const SYNC_STEPS: Record<
  Firmware,
  { untilAuthenticate: React.ReactNode[]; afterAuthenticate: React.ReactNode[] }
> = {
  [DeviceTypeCrossPoint]: {
    untilAuthenticate: [
      <>Go to Settings &gt; Connectivity &gt; CrossPoint Sync.</>,
      <>
        Enter the username, password, and Sync Server URL above. The OPDS server
        takes the same username and password: this one Device covers both.
      </>,
      <>Leave Server Type on CrossPoint.</>,
      <>
        Set Document Matching to Binary. With Filename, the default, Shisho
        doesn&apos;t recognize the books it sent.
      </>,
      <>
        Leave Sync Behavior on Smart Sync to keep whichever position is further
        along, or choose Ask Every Time to pick each time they differ.
      </>,
      <>
        Leave Sync Clippings off. Shisho doesn&apos;t sync clippings, and with
        it on, your position doesn&apos;t sync at all.
      </>,
      <>
        Turn on Sync On Sleep to send your position when the reader sleeps, if
        you like. It only sends a position further along than Shisho&apos;s.
      </>,
      <>
        Choose Authenticate. Sign Up doesn&apos;t work here: this Device is your
        account.
      </>,
    ],
    afterAuthenticate: [
      <>
        Once you&apos;ve downloaded a book, open it, press Confirm, and choose
        Sync Progress.
      </>,
    ],
  },
  [DeviceTypeCrossInk]: {
    untilAuthenticate: [
      <>Go to Settings &gt; System &gt; Sync Server.</>,
      <>
        Enter the username, password, and Sync Server URL above. The OPDS server
        takes the same username and password: this one Device covers both. Enter
        them before the settings below, since changing them later turns Sync on
        Sleep off.
      </>,
      <>Leave Server Type on CrossPoint.</>,
      <>
        Choose Authenticate. It says this server syncs progress only, which is
        expected: Shisho syncs your position, not stats or clippings. Sign Up
        doesn&apos;t work here: this Device is your account.
      </>,
    ],
    afterAuthenticate: [
      <>
        Under What to Sync, leave Bookmarks off. Reading Stats and Clippings
        stay off on their own.
      </>,
      <>
        Under Sync Options, turn on Sync on Sleep to send your position when the
        reader sleeps on a book page, if you like. Leave Sync Behavior on Smart
        Sync to keep whichever position is further along, or choose Ask on
        Conflicts to pick each time they differ.
      </>,
      <>
        Set Document Matching to Binary and confirm. With Filename, the default,
        Shisho doesn&apos;t recognize the books it sent.
      </>,
      <>
        Once you&apos;ve downloaded a book, open it, open the menu, and choose
        Sync Book. File Transfer &gt; Sync Books syncs every book on the reader.
      </>,
    ],
  },
};

// How to keep an earlier position, in each firmware's words.
const KEEP_EARLIER: Record<Firmware, string> = {
  [DeviceTypeCrossPoint]:
    "To keep a position you went back to, set Sync Behavior to Ask Every Time, sync, and choose Upload local progress.",
  [DeviceTypeCrossInk]:
    "To keep a position you went back to, set Sync Behavior to Ask on Conflicts, sync, and choose Upload Local Progress.",
};

export const CrossPointSyncSetup = ({ device }: { device: DeviceResponse }) => {
  const { user } = useAuth();
  const firmware = device.device_type;
  if (!isCrossPointFamily(firmware)) return null;
  const steps = SYNC_STEPS[firmware];
  return (
    <div className="space-y-4">
      {user && <CopyField label="Username" value={user.username} />}
      <CopyField label="Password" value={device.credential} />
      <CopyField label="Sync Server URL" url value={koreaderSyncURL()} />
      <ol
        aria-label={`${DEVICE_TYPE_LABELS[firmware]} sync setup`}
        className={stepsClass}
      >
        {[...steps.untilAuthenticate, ...steps.afterAuthenticate].map(
          (step, i) => (
            <li key={i}>{step}</li>
          ),
        )}
      </ol>
      <SyncServerStatus device={device} />
      <p className="text-sm text-muted-foreground">{KEEP_EARLIER[firmware]}</p>
      <p className="text-sm text-muted-foreground">
        These readers send only your position, so Shisho estimates your reading
        time from when you sync. See the{" "}
        <NotWorkingLink href={`${DOCS_URL}/crosspoint`}>
          CrossPoint and CrossInk guide
        </NotWorkingLink>{" "}
        for what syncs.
      </p>
    </div>
  );
};

/**
 * The sync steps that come after Authenticate, numbered as in the full
 * setup, for once the sync server has signed in.
 */
export const CrossPointSyncFinish = ({
  device,
}: {
  device: DeviceResponse;
}) => {
  const firmware = device.device_type;
  if (!isCrossPointFamily(firmware)) return null;
  const steps = SYNC_STEPS[firmware];
  return (
    <ol
      aria-label={`${DEVICE_TYPE_LABELS[firmware]} sync steps after Authenticate`}
      className={stepsClass}
      start={steps.untilAuthenticate.length + 1}
    >
      {steps.afterAuthenticate.map((step, i) => (
        <li key={i}>{step}</li>
      ))}
    </ol>
  );
};

/** A CrossPoint or CrossInk Device's sync server setup, under its heading. */
export const CrossPointSyncSection = ({
  device,
}: {
  device: DeviceResponse;
}) => (
  <section aria-labelledby="crosspoint-sync-heading" className="space-y-3">
    <h3 className="text-sm font-medium" id="crosspoint-sync-heading">
      Sync your position
    </h3>
    <CrossPointSyncSetup device={device} />
  </section>
);

/** A CrossPoint or CrossInk Device's OPDS setup, under its heading. */
export const CrossPointOPDSSection = ({
  device,
}: {
  device: DeviceResponse;
}) => (
  <section aria-labelledby="crosspoint-opds-heading" className="space-y-3">
    <h3 className="text-sm font-medium" id="crosspoint-opds-heading">
      Download books
    </h3>
    <CrossPointOPDSSetup device={device} />
  </section>
);

/**
 * Both halves of a CrossPoint or CrossInk Device's setup, sync first, as
 * both firmwares list the sync server before OPDS Servers.
 */
export const CrossPointSetup = ({ device }: { device: DeviceResponse }) => (
  <div className="space-y-6">
    <CrossPointSyncSection device={device} />
    <CrossPointOPDSSection device={device} />
  </div>
);
