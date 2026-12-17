import { error, fail, redirect } from "@sveltejs/kit";
import { env } from "$lib/env.js";
import { getToken } from "$lib/server/auth.js";

const BACKEND = env.BACKEND_HOST || 'http://backend:8080';

function readPrice(form) {
  const amountRaw = (form.get("price_amount") || "").toString().trim().replace(",", ".");
  const currency = ((form.get("price_currency") || "RUB").toString().trim().toUpperCase() || "RUB");
  if (amountRaw === "") {
    return undefined;
  }
  const amount = Number(amountRaw);
  if (!Number.isFinite(amount) || amount < 0) {
    return null;
  }
  return {
    amount: amount.toFixed(2),
    number: amount.toFixed(2),
    currency,
  };
}

async function readImageBase64(form) {
  const imageObj = form.get("image");
  if (!imageObj || typeof imageObj === "string" || typeof imageObj.arrayBuffer !== "function") {
    return "";
  }
  if (typeof imageObj.size === "number" && imageObj.size === 0) {
    return "";
  }
  const imageBuffer = await imageObj.arrayBuffer();
  return Buffer.from(imageBuffer).toString("base64");
}

export async function load() {
  return {};
}

export const actions = {
  create: async ({ request, cookies }) => {
    const form = await request.formData();
    const token = getToken(cookies);
    const wishlist_id = form.get("wishlist_id");
    const title = form.get("title");
    const productUrl = form.get("url");
    const description = form.get("description");
    const is_booking_available = form.get("is_booking_available") === "on";

    const price = readPrice(form);
    if (price === null) {
      return fail(400, { error: "Некорректная цена" });
    }

    const base64Image = await readImageBase64(form);
    const product = {
      title: title,
      url: productUrl,
      description: description,
    };
    if (price) {
      product.price_from = price;
    }
    if (base64Image) {
      product.image = { src: base64Image };
    }

    const jsonRequest = {
      is_booking_available: is_booking_available,
      product: product,
    };
    const req = await fetch(BACKEND + '/api/wishlists/' + wishlist_id + "/items", {
      headers: {
        'authorization': token,
        'Content-Type': 'application/json',
      },
      method: 'POST',
      body: JSON.stringify(jsonRequest),
    });
    const status = req.status;
    const jsonResponse = await req.json();
    if (status !== 200) {
      throw error(status, jsonResponse);
    }
    throw redirect(302, "/wishlists/" + wishlist_id);
  },
  update: async ({ request, cookies }) => {
    const form = await request.formData();
    const token = getToken(cookies);
    const wishlist_id = form.get("wishlist_id");
    const product_id = form.get("product_id");
    const title = form.get("title");
    const productUrl = form.get("url");
    const description = form.get("description");
    const is_booking_available = form.get("is_booking_available") === "on";

    const price = readPrice(form);
    if (price === null) {
      return fail(400, { error: "Некорректная цена" });
    }

    const base64Image = await readImageBase64(form);
    const product = {
      id: product_id,
      title: title,
      url: productUrl,
      description: description,
    };
    if (price) {
      product.price_from = price;
    }
    if (base64Image) {
      product.image = { src: base64Image };
    }

    const jsonRequest = {
      is_booking_available: is_booking_available,
      product: product,
    };
    const req = await fetch(BACKEND + '/api/wishlists/' + wishlist_id + "/items/" + product_id, {
      headers: {
        'authorization': token,
        'Content-Type': 'application/json',
      },
      method: 'PUT',
      body: JSON.stringify(jsonRequest),
    });
    const status = req.status;
    const jsonResponse = await req.json();
    if (status !== 200) {
      throw error(status, jsonResponse);
    }
    throw redirect(302, "/wishlists/" + wishlist_id + "/items/" + product_id);
  }
};
