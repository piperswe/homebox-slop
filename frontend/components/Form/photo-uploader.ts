export interface PhotoPreview {
  photoName: string;
  file: File;
  fileBase64: string;
  primary: boolean;
}

export function dataURLtoFile(dataURL: string, fileName: string) {
  const separator = dataURL.indexOf(",");
  const metadata = dataURL.slice(0, separator).match(/^data:(image\/[a-z0-9.+-]+)((?:;[^,]*)?)$/i);
  if (separator < 0 || !metadata) throw new Error("Invalid image data URL");
  const [, mime, parameters] = metadata;
  const payload = dataURL.slice(separator + 1);
  const encoder = new TextEncoder();
  const parts = payload.split(/(%[0-9a-f]{2})/i);
  const bytes = parts.flatMap((part, index) => {
    if (index % 2 === 1) return [Number.parseInt(part.slice(1), 16)];
    if (part.includes("%")) throw new Error("Invalid data URL escape");
    return Array.from(encoder.encode(part));
  });
  const data = /(?:^|;)base64(?:;|$)/i.test(parameters ?? "")
    ? Uint8Array.from(atob(new TextDecoder().decode(Uint8Array.from(bytes))), character => character.charCodeAt(0))
    : Uint8Array.from(bytes);
  return new File([data], fileName, { type: mime });
}

export async function fileToPhotoPreview(file: File, primary = false): Promise<PhotoPreview> {
  const fileBase64 = await readFileAsDataUrl(file);

  return {
    photoName: file.name,
    file,
    fileBase64,
    primary,
  };
}

export async function filesToPhotoPreviews(files: FileList | File[], existingCount = 0): Promise<PhotoPreview[]> {
  const nextPhotos: PhotoPreview[] = [];

  for (const file of Array.from(files)) {
    nextPhotos.push(await fileToPhotoPreview(file, existingCount + nextPhotos.length === 0));
  }

  return nextPhotos;
}

export async function rotatePhotoPreview(photo: PhotoPreview): Promise<PhotoPreview> {
  const offScreenCanvas = document.createElement("canvas");
  const offScreenCanvasCtx = offScreenCanvas.getContext("2d");

  if (!offScreenCanvasCtx) {
    throw new Error("Canvas not supported");
  }

  const img = new Image();
  await new Promise<void>((resolve, reject) => {
    img.onload = () => resolve();
    img.onerror = () => reject(new Error("Failed to load image"));
    img.src = photo.fileBase64;
  });

  offScreenCanvas.height = img.width;
  offScreenCanvas.width = img.height;

  offScreenCanvasCtx.rotate((90 * Math.PI) / 180);
  offScreenCanvasCtx.translate(0, -offScreenCanvas.width);
  offScreenCanvasCtx.drawImage(img, 0, 0);

  const imageType = photo.fileBase64.match(/^data:(.+);base64/)?.[1] || "image/jpeg";
  const fileBase64 = offScreenCanvas.toDataURL(imageType, 1);

  offScreenCanvas.width = 0;
  offScreenCanvas.height = 0;

  return {
    ...photo,
    fileBase64,
    file: dataURLtoFile(fileBase64, photo.photoName),
  };
}

export function setPrimaryPhoto(photos: PhotoPreview[], index: number): PhotoPreview[] {
  if (!Number.isInteger(index) || index < 0 || index >= photos.length) return photos;
  return photos.map((photo, photoIndex) => ({ ...photo, primary: photoIndex === index }));
}

export function deletePhoto(photos: PhotoPreview[], index: number): PhotoPreview[] {
  const nextPhotos = photos.filter((_, photoIndex) => photoIndex !== index);
  if (nextPhotos.length > 0 && !nextPhotos.some(photo => photo.primary)) {
    nextPhotos[0] = { ...nextPhotos[0]!, primary: true };
  }
  return nextPhotos;
}

async function readFileAsDataUrl(file: File): Promise<string> {
  return await new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = event => resolve(event.target?.result as string);
    reader.onerror = () => reject(new Error(`Failed to read file: ${file.name}`));
    reader.readAsDataURL(file);
  });
}
