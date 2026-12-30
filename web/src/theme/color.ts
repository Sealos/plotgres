/** A colour in OKLCh: how light it is from 0 to 1, how strong, and its hue in radians. */
export interface Lch {
  l: number;
  c: number;
  h: number;
}

type Vector = readonly [number, number, number];
type Matrix = readonly [Vector, Vector, Vector];

const multiply = (matrix: Matrix, [x, y, z]: Vector): Vector => {
  const row = ([a, b, c]: Vector) => a * x + b * y + c * z;
  return [row(matrix[0]), row(matrix[1]), row(matrix[2])];
};
const each = ([x, y, z]: Vector, change: (value: number) => number): Vector => [change(x), change(y), change(z)];

const toLinear = (value: number) => (value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4);
const fromLinear = (value: number) => (value <= 0.0031308 ? value * 12.92 : 1.055 * value ** (1 / 2.4) - 0.055);
const between0And1 = (value: number) => Math.min(Math.max(value, 0), 1);

/** Red, green and blue as amounts of light. `hex` is written like #a8d1f7. */
const lightOf = (hex: string): Vector =>
  each([1, 3, 5], (start) => toLinear(parseInt(hex.slice(start, start + 2), 16) / 255));
const hexOf = (light: Vector) =>
  `#${each(light, (value) => Math.round(fromLinear(between0And1(value)) * 255))
    .map((value) => value.toString(16).padStart(2, "0"))
    .join("")}`;

/** How bright a colour is for the contrast rules of WCAG 2. */
export function luminance(hex: string): number {
  const [red, green, blue] = lightOf(hex);
  return 0.2126 * red + 0.7152 * green + 0.0722 * blue;
}

/** The contrast of WCAG 2, from 1 to 21. */
export function contrast(a: string, b: string): number {
  const [one, other] = [luminance(a), luminance(b)];
  return (Math.max(one, other) + 0.05) / (Math.min(one, other) + 0.05);
}

// OKLab, by Björn Ottosson.
const lightToCones: Matrix = [
  [0.4122214708, 0.5363325363, 0.0514459929],
  [0.2119034982, 0.6806995451, 0.1073969566],
  [0.0883024619, 0.2817188376, 0.6299787005],
];
const conesToLab: Matrix = [
  [0.2104542553, 0.793617785, -0.0040720468],
  [1.9779984951, -2.428592205, 0.4505937099],
  [0.0259040371, 0.7827717662, -0.808675766],
];
const labToCones: Matrix = [
  [1, 0.3963377774, 0.2158037573],
  [1, -0.1055613458, -0.0638541728],
  [1, -0.0894841775, -1.291485548],
];
const conesToLight: Matrix = [
  [4.0767416621, -3.3077115913, 0.2309699292],
  [-1.2684380046, 2.6097574011, -0.3413193965],
  [-0.0041960863, -0.7034186147, 1.707614701],
];

const labOf = (light: Vector) => multiply(conesToLab, each(multiply(lightToCones, light), Math.cbrt));

export function toLch(hex: string): Lch {
  const [l, a, b] = labOf(lightOf(hex));
  return { l, c: Math.hypot(a, b), h: Math.atan2(b, a) };
}

/** The nearest colour that a screen can show: just as light and with the same hue, but weaker if it has to be. */
export function toHex({ l, c, h }: Lch): string {
  const lightness = between0And1(l);
  for (let strength = c; ; strength = strength < 0.002 ? 0 : strength * 0.94) {
    const light = multiply(
      conesToLight,
      each(multiply(labToCones, [lightness, strength * Math.cos(h), strength * Math.sin(h)]), (value) => value ** 3),
    );
    if (strength === 0 || light.every((value) => value > -0.0005 && value < 1.0005)) {
      return hexOf(light);
    }
  }
}

/** What people with a colour vision deficiency see. Machado, Oliveira and Fernandes (2009), severity 1. */
const visions: readonly Matrix[] = [
  [
    [1, 0, 0],
    [0, 1, 0],
    [0, 0, 1],
  ],
  [
    [0.152286, 1.052583, -0.204868],
    [0.114503, 0.786281, 0.099216],
    [-0.003882, -0.048116, 1.051998],
  ],
  [
    [0.367322, 0.860646, -0.227968],
    [0.280085, 0.672501, 0.047413],
    [-0.01182, 0.04294, 0.968881],
  ],
  [
    [1.255528, -0.076749, -0.178779],
    [-0.078411, 0.930809, 0.147602],
    [0.004733, 0.691367, 0.3039],
  ],
];

/** How different two colours are for those who see the least difference. Below 8, they can be taken for each other. */
export function leastDistance(a: string, b: string): number {
  return Math.min(
    ...visions.map((vision) => {
      const [one, other] = [a, b].map((hex) => labOf(each(multiply(vision, lightOf(hex)), between0And1))) as [
        Vector,
        Vector,
      ];
      return Math.hypot(one[0] - other[0], one[1] - other[1], one[2] - other[2]) * 100;
    }),
  );
}
