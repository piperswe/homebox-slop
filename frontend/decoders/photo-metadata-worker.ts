import { load } from "exifreader";
import { embeddedMetadata } from "./parsers/metadata";

function read(input: Uint8Array<ArrayBuffer>) {
  const result = load(input, {
    expanded: true,
    includeTags: {
      exif: [
        "Make",
        "Model",
        "LensModel",
        "DateTimeOriginal",
        "OffsetTimeOriginal",
        "ExposureTime",
        "FNumber",
        "ISOSpeedRatings",
        "PhotographicSensitivity",
      ],
    },
  });
  const exif = result.exif;
  if (!exif) return;
  const make = exif.Make?.description;
  const model = exif.Model?.description;
  return embeddedMetadata({
    camera:
      model && make && model.toLowerCase().startsWith(make.toLowerCase())
        ? model
        : [make, model].filter(Boolean).join(" "),
    lens: exif.LensModel?.description,
    captured: [exif.DateTimeOriginal?.description, exif.OffsetTimeOriginal?.description].filter(Boolean).join(" "),
    exposure: exif.ExposureTime?.description,
    aperture: exif.FNumber?.description,
    iso: exif.ISOSpeedRatings?.description,
  });
}

self.onmessage = ({ data }: MessageEvent<{ input: ArrayBuffer }>) => {
  try {
    self.postMessage(read(new Uint8Array(data.input)));
  } catch {
    self.postMessage(undefined);
  } finally {
    self.close();
  }
};
