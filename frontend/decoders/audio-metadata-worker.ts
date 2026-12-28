import { parseBuffer } from "music-metadata";
import { embeddedMetadata } from "./parsers/metadata";

async function read(input: Uint8Array<ArrayBuffer>) {
  const { common } = await parseBuffer(input, undefined, { skipCovers: true });
  return embeddedMetadata({
    title: common.title,
    artist: common.artist ?? common.artists?.slice(0, 16).join(", "),
    album: common.album,
    track:
      common.trackNumber == null
        ? undefined
        : common.trackTotal
          ? `${common.trackNumber} / ${common.trackTotal}`
          : common.trackNumber,
    year: common.year,
    genre: common.genres?.slice(0, 16).join(", "),
  });
}

self.onmessage = async ({ data }: MessageEvent<{ input: ArrayBuffer }>) => {
  try {
    self.postMessage(await read(new Uint8Array(data.input)));
  } catch {
    self.postMessage(undefined);
  } finally {
    self.close();
  }
};
