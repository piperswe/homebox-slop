import { describe, expect, it } from "vitest";
import { structured } from "../../decoders/parsers/structured";

const bytes = (markup: string) => new TextEncoder().encode(markup);

function trackPoints(size: number) {
  return '<trkpt lat="45" lon="-120"/>'.repeat(size);
}

describe("route preview limits", () => {
  it.each([10000, 10001])("marks a GPX track of %i points only when points are omitted", size => {
    const result = structured("gpx", bytes(`<gpx><trk><trkseg>${trackPoints(size)}</trkseg></trk></gpx>`));
    expect(result.paths?.[0]?.points).toHaveLength(10000);
    expect(result.partial).toBe(size > 10000);
  });

  it.each([10000, 10001])("marks a KML line of %i points only when points are omitted", size => {
    const result = structured(
      "kml",
      bytes(`<kml><LineString><coordinates>${"-120,45,200 ".repeat(size)}</coordinates></LineString></kml>`)
    );
    expect(result.paths?.[0]?.points).toHaveLength(10000);
    expect(result.partial).toBe(size > 10000);
  });

  it("streams indented Garmin extension-heavy GPX tracks without materializing the XML tree", () => {
    const point = `<trkpt lat="45" lon="-120">
      <ele>200</ele>
      <extensions>
        <g:TrackPointExtension><g:hr>110</g:hr><g:cad>76</g:cad><g:atemp>17</g:atemp></g:TrackPointExtension>
      </extensions>
    </trkpt>\n`;
    const result = structured(
      "gpx",
      bytes(`<gpx xmlns:g="urn:fixture:garmin"><trk><trkseg>${point.repeat(7201)}</trkseg></trk></gpx>`)
    );
    expect(result.paths?.[0]?.points).toHaveLength(7201);
    expect(result.partial).toBe(false);
  });

  it("keeps partial status from a long GPX route when a later waypoint fits", () => {
    const points = '<rtept lat="45" lon="-120"/>'.repeat(10001);
    const result = structured("gpx", bytes(`<gpx><rte>${points}</rte><wpt lat="45" lon="-120"/></gpx>`));
    expect(result.paths?.map(path => path.points.length)).toEqual([10000, 1]);
    expect(result.partial).toBe(true);
  });

  it.each([99, 100])("handles %i GPX paths plus a waypoint at the page boundary", count => {
    const segment = `<trkseg>${trackPoints(2)}</trkseg>`;
    const result = structured("gpx", bytes(`<gpx><trk>${segment.repeat(count)}</trk><wpt lat="45" lon="-120"/></gpx>`));
    expect(result.paths).toHaveLength(100);
    expect(result.partial).toBe(count === 100);
  });

  it.each([100, 150])("keeps the track when %i waypoints appear first", count => {
    const waypoints = '<wpt lat="45" lon="-120"/>'.repeat(count);
    const result = structured("gpx", bytes(`<gpx>${waypoints}<trk><trkseg>${trackPoints(500)}</trkseg></trk></gpx>`));
    expect(result.paths?.[0]?.points).toHaveLength(500);
    expect(result.paths).toHaveLength(100);
    expect(result.partial).toBe(true);
  });

  it("keeps a track and route ahead of waypoint-first GPX data", () => {
    const waypoints = '<wpt lat="45" lon="-120"/>'.repeat(99);
    const route = '<rte><rtept lat="45" lon="-120"/><rtept lat="45" lon="-121"/></rte>';
    const result = structured(
      "gpx",
      bytes(`<gpx>${waypoints}${route}<trk><trkseg>${trackPoints(500)}</trkseg></trk></gpx>`)
    );
    expect(result.paths?.slice(0, 2).map(path => path.points.length)).toEqual([500, 2]);
    expect(result.paths).toHaveLength(100);
    expect(result.partial).toBe(true);
  });

  it.each([100, 101])("handles %i KML paths at the page boundary", count => {
    const line = "<LineString><coordinates>-120,45 -121,46</coordinates></LineString>";
    const result = structured("kml", bytes(`<kml><MultiGeometry>${line.repeat(count)}</MultiGeometry></kml>`));
    expect(result.paths).toHaveLength(100);
    expect(result.partial).toBe(count === 101);
  });
});
