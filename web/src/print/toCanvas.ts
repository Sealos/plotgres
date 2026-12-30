import { loadForCanvas } from "../charts/PaperMap";

// Draws a part of the page on a canvas. It knows only what the parts of a chart use: grounds, borders, texts, canvases and the
// shapes of maps. So it needs no library, and nothing that the content security policy forbids.

const isSeen = (color: string) => color !== "transparent" && !/(,|\/)\s*0\)$/.test(color);

/** The lines of a text as the browser broke them, with the place of each one. */
function linesOf(node: Text): { text: string; left: number; top: number; height: number }[] {
  const lines: { text: string; left: number; top: number; height: number }[] = [];
  const range = document.createRange();
  let at = 0;
  for (const character of node.data) {
    range.setStart(node, at);
    at += character.length;
    range.setEnd(node, at);
    const [place] = range.getClientRects();
    if (place === undefined || place.width === 0) {
      continue; // White space that is not shown.
    }
    const last = lines.at(-1);
    if (last === undefined || Math.abs(place.top - last.top) > place.height / 2) {
      lines.push({ text: character, left: place.left, top: place.top, height: place.height });
    } else {
      last.text += character;
      last.left = Math.min(last.left, place.left);
    }
  }
  return lines;
}

function drawText(context: CanvasRenderingContext2D, node: Text, style: CSSStyleDeclaration) {
  context.fillStyle = style.color;
  context.font = `${style.fontStyle} ${style.fontWeight} ${style.fontSize} ${style.fontFamily}`;
  context.direction = style.direction === "rtl" ? "rtl" : "ltr";
  context.textAlign = "left";
  context.textBaseline = "alphabetic";
  if ("letterSpacing" in context) {
    context.letterSpacing = style.letterSpacing === "normal" ? "0px" : style.letterSpacing;
  }
  const room =
    style.textOverflow === "ellipsis" &&
    node.parentElement !== null &&
    node.parentElement.scrollWidth > node.parentElement.clientWidth
      ? node.parentElement.clientWidth
      : Infinity;
  // A name that lies over shapes has a border in the colour of the ground, which is a shadow on the page.
  const [border] = /^[a-z]+\([^)]*\)/.exec(style.textShadow) ?? [];
  for (const { text, left, top } of linesOf(node)) {
    const line = cutText(context, text.replace(/\s/g, " "), room);
    const base = top + context.measureText(text).fontBoundingBoxAscent;
    if (border !== undefined) {
      context.strokeStyle = border;
      context.lineWidth = 3;
      context.lineJoin = "round";
      context.strokeText(line, left, base);
    }
    context.fillText(line, left, base);
  }
}

/** The text with an ellipsis where the page cuts it. */
function cutText(context: CanvasRenderingContext2D, text: string, room: number): string {
  if (room === Infinity) {
    return text;
  }
  const letters = Array.from(text);
  const start = (count: number) => `${letters.slice(0, count).join("")}…`;
  let [low, high] = [0, letters.length];
  while (low < high) {
    // How many letters fit. A value can have millions, so not one after the other.
    const middle = Math.ceil((low + high) / 2);
    if (context.measureText(start(middle)).width <= room) {
      low = middle;
    } else {
      high = middle - 1;
    }
  }
  return `${letters.slice(0, low).join("").trimEnd()}…`;
}

function drawBox(context: CanvasRenderingContext2D, { left, top, width, height }: DOMRect, style: CSSStyleDeclaration) {
  if (isSeen(style.backgroundColor)) {
    const radius = style.borderTopLeftRadius;
    const pixels = radius.endsWith("%") ? (Math.min(width, height) * parseFloat(radius)) / 100 : parseFloat(radius);
    context.fillStyle = style.backgroundColor;
    context.beginPath();
    context.roundRect(left, top, width, height, Math.min(pixels || 0, width / 2, height / 2));
    context.fill();
  }
  for (const side of ["top", "right", "bottom", "left"] as const) {
    const size = parseFloat(style.getPropertyValue(`border-${side}-width`)) || 0;
    const form = style.getPropertyValue(`border-${side}-style`);
    const color = style.getPropertyValue(`border-${side}-color`);
    if (size === 0 || form === "none" || !isSeen(color)) {
      continue;
    }
    const half = size / 2;
    const [fromX, toX] =
      side === "left"
        ? [left + half, left + half]
        : side === "right"
          ? [left + width - half, left + width - half]
          : [left, left + width];
    const [fromY, toY] =
      side === "top"
        ? [top + half, top + half]
        : side === "bottom"
          ? [top + height - half, top + height - half]
          : [top, top + height];
    context.strokeStyle = color;
    context.lineWidth = size;
    context.setLineDash(form === "dotted" ? [size, size] : form === "dashed" ? [3 * size, 3 * size] : []);
    context.beginPath();
    context.moveTo(fromX, fromY);
    context.lineTo(toX, toY);
    context.stroke();
    context.setLineDash([]);
  }
}

/** A text of an SVG, which can be turned. Its middle is at its place. */
function drawLabel(context: CanvasRenderingContext2D, text: SVGTextElement, style: CSSStyleDeclaration) {
  const { a, b, c, d, e, f } = text.transform.baseVal.consolidate()?.matrix ?? new DOMMatrix();
  context.transform(a, b, c, d, e, f);
  context.fillStyle = style.fill;
  context.font = `${style.fontStyle} ${style.fontWeight} ${style.fontSize} ${style.fontFamily}`;
  context.textAlign = "center";
  context.textBaseline = "middle";
  context.fillText(text.textContent, Number(text.getAttribute("x")), Number(text.getAttribute("y")));
}

/** The shapes of PaperMap, of a Sankey diagram and of the rings of a sunburst. */
async function drawShapes(context: CanvasRenderingContext2D, svg: SVGSVGElement) {
  const { left, top, width } = svg.getBoundingClientRect();
  const view = svg.viewBox.baseVal;
  const scale = width / view.width;
  context.save();
  context.translate(left, top);
  context.scale(scale, scale);
  context.translate(-view.x, -view.y);
  context.beginPath();
  context.rect(view.x, view.y, view.width, view.height);
  context.clip();
  for (const shape of svg.querySelectorAll<SVGGraphicsElement>("image, path, circle, text")) {
    const style = getComputedStyle(shape);
    const number = (name: string) => Number(shape.getAttribute(name));
    context.save();
    if (shape instanceof SVGImageElement) {
      try {
        const picture = await loadForCanvas(shape.href.baseVal);
        if ("filter" in context) {
          context.filter = style.filter;
        }
        context.drawImage(picture, number("x"), number("y"), number("width"), number("height"));
      } catch {
        // The map has a hole there, as on the screen.
      }
    } else if (shape instanceof SVGTextElement) {
      drawLabel(context, shape, style);
    } else {
      const path = new Path2D(shape.getAttribute("d") ?? undefined);
      if (shape instanceof SVGCircleElement) {
        path.arc(number("cx"), number("cy"), number("r"), 0, 2 * Math.PI);
      }
      if (style.fill !== "none") {
        context.globalAlpha = Number(style.fillOpacity);
        context.fillStyle = style.fill;
        context.fill(path, style.fillRule === "evenodd" ? "evenodd" : "nonzero");
      }
      if (style.stroke !== "none") {
        context.globalAlpha = Number(style.strokeOpacity);
        context.strokeStyle = style.stroke;
        context.lineWidth = parseFloat(style.strokeWidth);
        context.setLineDash(style.strokeDasharray === "none" ? [] : style.strokeDasharray.split(",").map(parseFloat));
        context.stroke(path);
      }
    }
    context.restore();
  }
  context.restore();
}

async function draw(context: CanvasRenderingContext2D, element: Element) {
  const style = getComputedStyle(element);
  // What only screen readers read is cut away.
  if (style.display === "none" || style.visibility === "hidden" || style.clipPath !== "none") {
    return;
  }
  const place = element.getBoundingClientRect();
  context.save();
  context.globalAlpha *= Number(style.opacity);
  drawBox(context, place, style);
  if (element instanceof HTMLCanvasElement) {
    context.drawImage(element, place.left, place.top, place.width, place.height);
  } else if (element instanceof SVGSVGElement) {
    await drawShapes(context, element);
  } else {
    for (const child of element.childNodes) {
      if (child instanceof Text) {
        drawText(context, child, style);
      } else if (child instanceof Element) {
        await draw(context, child);
      }
    }
  }
  context.restore();
}

/** Makes a picture of an element, with `ratio` pixels for each one of the page. */
export async function toCanvas(element: HTMLElement, ratio: number): Promise<HTMLCanvasElement> {
  const { left, top, width, height } = element.getBoundingClientRect();
  const canvas = document.createElement("canvas");
  canvas.width = Math.round(width * ratio);
  canvas.height = Math.round(height * ratio);
  const context = canvas.getContext("2d");
  if (context === null) {
    throw new Error("This browser cannot draw a picture");
  }
  context.scale(ratio, ratio);
  context.translate(-left, -top);
  await draw(context, element);
  return canvas;
}
