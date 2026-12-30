/** Latitude and longitude, as Leaflet has them. GeoJSON has them the other way round. */
export type Position = [latitude: number, longitude: number];

/** What one value of a result draws. */
export interface Shapes {
  points: Position[];
  lines: Position[][];
  /** Each area has its outline first and then its holes. */
  areas: Position[][][];
}

export type ReadPlace =
  | { state: "place"; shapes: Shapes; positions: number; simplified: boolean }
  /** Has no coordinates, such as POINT EMPTY. */
  | { state: "empty" }
  /** Coordinates that are no longitude and latitude in degrees. */
  | { state: "outside" }
  | { state: "unknown" };

const isOnEarth = (latitude: number, longitude: number) => Math.abs(latitude) <= 90 && Math.abs(longitude) <= 360;

class Outside extends Error {}

/** Collects shapes, and throws for what is none. */
class Collector {
  readonly shapes: Shapes = { points: [], lines: [], areas: [] };
  positions = 0;

  #position(value: unknown): Position {
    const [longitude, latitude] = value as [unknown, unknown];
    if (typeof longitude !== "number" || typeof latitude !== "number") {
      throw new TypeError("Not a position");
    }
    if (!isOnEarth(latitude, longitude)) {
      throw new Outside();
    }
    this.positions++;
    return [latitude, longitude];
  }

  #line(value: unknown): Position[] {
    return (value as unknown[]).map((position) => this.#position(position));
  }

  #area(value: unknown) {
    const rings = (value as unknown[]).map((ring) => this.#line(ring));
    if (rings.length > 0) {
      this.shapes.areas.push(rings);
    }
  }

  point(value: unknown) {
    if ((value as unknown[]).length > 0) {
      this.shapes.points.push(this.#position(value));
    }
  }

  line(value: unknown) {
    const line = this.#line(value);
    // Nobody would see a line with one point.
    if (line.length === 1) {
      this.shapes.points.push(...line);
    } else if (line.length > 1) {
      this.shapes.lines.push(line);
    }
  }

  add(object: unknown, depth = 0) {
    const { type, coordinates, geometries, geometry, features } = object as Record<string, unknown>;
    const each = (values: unknown, use: (value: unknown) => void) => {
      (values as unknown[]).forEach(use);
    };
    if (depth > 10) {
      throw new TypeError("Too deep");
    }
    switch (type) {
      case "Point":
        this.point(coordinates);
        break;
      case "MultiPoint":
        each(coordinates, (value) => {
          this.point(value);
        });
        break;
      case "LineString":
        this.line(coordinates);
        break;
      case "MultiLineString":
        each(coordinates, (value) => {
          this.line(value);
        });
        break;
      case "Polygon":
        this.#area(coordinates);
        break;
      case "MultiPolygon":
        each(coordinates, (value) => {
          this.#area(value);
        });
        break;
      case "GeometryCollection":
        each(geometries, (value) => {
          this.add(value, depth + 1);
        });
        break;
      case "Feature":
        if (geometry !== null) {
          this.add(geometry, depth + 1);
        }
        break;
      case "FeatureCollection":
        each(features, (value) => {
          this.add(value, depth + 1);
        });
        break;
      default:
        throw new TypeError("Not GeoJSON");
    }
  }
}

function collect(fill: (collector: Collector) => void, simplified = false): ReadPlace {
  const collector = new Collector();
  try {
    fill(collector);
  } catch (error) {
    return { state: error instanceof Outside ? "outside" : "unknown" };
  }
  return collector.positions === 0
    ? { state: "empty" }
    : { state: "place", shapes: collector.shapes, positions: collector.positions, simplified };
}

/**
 * The positions of a line in the format of encoded polylines, or undefined if the text is none:
 * https://developers.google.com/maps/documentation/utilities/polylinealgorithm
 */
export function decodePolyline(text: string, decimals = 5): Position[] | undefined {
  const line: Position[] = [];
  const factor = 10 ** decimals;
  let [at, latitude, longitude] = [0, 0, 0];
  const next = () => {
    let [value, shift, byte] = [0, 0, 32];
    while (byte >= 32) {
      byte = text.charCodeAt(at++) - 63;
      if (!(byte >= 0 && byte < 64) || shift > 30) {
        return undefined;
      }
      value |= (byte & 31) << shift;
      shift += 5;
    }
    return (value & 1) === 1 ? ~(value >> 1) : value >> 1;
  };
  while (at < text.length) {
    const [north, east] = [next(), next()];
    if (north === undefined || east === undefined) {
      return undefined;
    }
    latitude += north;
    longitude += east;
    line.push([latitude / factor, longitude / factor]);
  }
  return line;
}

/** Reads GeoJSON, or an encoded polyline. */
export function readPlace(value: string): ReadPlace {
  // A polyline can begin with a brace too, but has no quotes.
  if (/^\s*\{\s*["}]/.test(value)) {
    return collect((collector) => {
      collector.add(JSON.parse(value));
    }, value.startsWith('{"points":'));
  }
  const line = value === "" ? undefined : decodePolyline(value);
  return line === undefined
    ? { state: "unknown" }
    : collect((collector) => {
        collector.line(line.map(([latitude, longitude]) => [longitude, latitude]));
      });
}

/** Reads two numbers of PostgreSQL. */
export const readPosition = (latitude: string, longitude: string): ReadPlace =>
  latitude === "" || longitude === ""
    ? { state: "unknown" }
    : collect((collector) => {
        collector.point([Number(longitude), Number(latitude)]);
      });
