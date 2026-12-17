import { error, redirect } from "@sveltejs/kit";
import { env } from "$lib/env.js";
import { getToken } from "$lib/server/auth.js";

const BACKEND = env.BACKEND_HOST || 'http://backend:8080';

export async function load() {
  return {};
}

export const actions = {
  default: async ({ request, cookies }) => {
    const form = await request.formData();
    const token = getToken(cookies);

    const title = form.get("title");
    const description = form.get("description");
    const is_default = form.get("is_default") === "true";
    const show_rating = form.get("show_rating") === "true";
    const id = form.get("id");

    let avatar = null;
    const imageObj = form.get("image");
    if (imageObj && typeof imageObj !== "string" && typeof imageObj.arrayBuffer === "function") {
      const isEmpty = typeof imageObj.size === "number" && imageObj.size === 0;
      if (!isEmpty) {
        const imageBuffer = await imageObj.arrayBuffer();
        const base64Image = Buffer.from(imageBuffer).toString("base64");
        if (base64Image) {
          avatar = {
            src: base64Image,
          };
        }
      }
    }

    const jsonRequest = {
      wishlist: {
        title: title,
        description: description,
        is_default: is_default,
        show_rating: show_rating,
        avatar: avatar,
      },
    };
    const req = await fetch(BACKEND + '/api/wishlists/' + id, {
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
    throw redirect(302, '/wishlists/' + id);
  }
};
