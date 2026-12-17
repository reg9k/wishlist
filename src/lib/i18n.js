import { dictionary, locale, _, init } from 'svelte-i18n';

init({
    fallbackLocale: 'en',
    initialLocale: 'en',
});

const translates = {
    loading: {
        en: "Loading",
        ru: "Загрузка",
    },
    wishes: {
        en: "Wishes",
        ru: "Желания",
    },
    edit_link: {
        en: "Edit",
        ru: "Изм.",
    },
    edit_button: {
        en: "Edit",
        ru: "Изменить",
    },
    copy_link: {
        en: "Copy Link",
        ru: "Копировать Ссылку",
    },
    link_copied: {
        en: "Link copied to clipboard!",
        ru: "Ссылка скопирована!",
    },
    share: {
        en: "Share",
        ru: "Поделиться",
    },
    booked_by_you: {
        en: "Booked by you",
        ru: "Забронировано вами",
    },
    booked: {
        en: "Booked",
        ru: "Забронировано",
    },
    you_didnt_add_wishes: {
        en: "You don't have wishes yet",
        ru: "Вы пока не добавили желаний",
    },
    didnt_add_wishes: {
        en: "There are no wishes in this wishlist yet",
        ru: "В этом списке пока нет желаний",
    },
    create_first_wish: {
        en: "Create the First Wish",
        ru: "Добавить первое желание",
    },
    go_my_list: {
        en: "Go to My Wishlist",
        ru: "Перейти в мой Вишлист",
    },
    create_your_list: {
        en: "Create your Wishlist!",
        ru: "Создайте свой Вишлист!",
    },
    edit: {
        en: "Edit",
        ru: "Редактировать",
    },
    title: {
        en: "Title",
        ru: "Название",
    },
    description: {
        en: "Description",
        ru: "Описание",
    },
    add_wish: {
        en: "Add Wish",
        ru: "Добавление желания",
    },
    remove: {
        en: "Remove",
        ru: "Удалить",
    },
    removing: {
        en: "Removing",
        ru: "Удаление",
    },
    removing_question: {
        en: "Are you sure you want to remove this wish?",
        ru: "Вы уверены, что хотите удалить это желание?",
    },
    book: {
        en: "Book",
        ru: "Бронировать",
    },
    booking: {
        en: "Booking",
        ru: "Бронирование",
    },
    booking_question: {
        en: "Are you sure you want to book this wish?",
        ru: "Вы уверены, что хотите забронировать это желание?",
    },
    booking_question_owner: {
        en: "Are you sure you want to mark this wish as booked?\nYour friends will not be able to book it.",
        ru: "Вы уверены, что хотите отметить это желание забронированным?\nВаши друзья не смогут его забронировать.",
    },
    unbook: {
        en: "Unbook",
        ru: "Снять бронь",
    },
    unbooking: {
        en: "Unbooking",
        ru: "Снятие бронирования",
    },
    unbooking_question: {
        en: "Are you sure you want to unbook this wish?\nOther users will be able to book it.",
        ru: "Вы уверены, что хотите снять бронь с этого желания?\nЕго смогут забронировать другие пользователи.",
    },
    unbooking_question_owner: {
        en: "Someone already booked your wish.\nAre you sure you want to unbook it?\nUser will be notified.",
        ru: "Кто-то уже забронировал ваше желание. Вы уверены, что хотите снять бронь?\nПользователь будет уведомлён об этом.",
    },
    copy_wish: {
        en: "Want too!",
        ru: "Тоже хочу!",
    },
    wish_copied: {
        en: "Wish copied to you List!",
        ru: "Желание скопировано в ваш Вишлист!",
    },
    open_wish_link: {
        en: "Go to Wish Link",
        ru: "Открыть ссылку на желание",
    },
    save: {
        en: "Save",
        ru: "Сохранить",
    },
    saving: {
        en: "Saving",
        ru: "Сохранение",
    },
    rating_title: {
        en: "Wishlist rating",
        ru: "Рейтинг желаний",
    },
    rating_hint: {
        en: "Show numbers on photos",
        ru: "Показывать номера на фото",
    },
    add_wish_action: {
        en: "Add a wish",
        ru: "Добавить желание",
    },
    product_link: {
        en: "Product link",
        ru: "Ссылка на товар",
    },
    recognize: {
        en: "Recognize",
        ru: "Распознать",
    },
    parse_hint: {
        en: "Paste a product link and tap \"Recognize\".",
        ru: "Вставьте ссылку на товар и нажмите «Распознать».",
    },
    add_manually: {
        en: "Add manually",
        ru: "Добавить вручную",
    },
    price: {
        en: "Price",
        ru: "Цена",
    },
    currency: {
        en: "Currency",
        ru: "Валюта",
    },
    friends: {
        en: "Friends",
        ru: "Друзья",
    },
    my_wishlists: {
        en: "My wishlists",
        ru: "Мои вишлисты",
    },
    subscribe: {
        en: "Subscribe",
        ru: "Подписаться",
    },
    unsubscribe: {
        en: "Unsubscribe",
        ru: "Отписаться",
    },
    no_friends: {
        en: "No one here yet. Open a friend's wishlist link and subscribe.",
        ru: "Пока никого нет. Откройте ссылку на вишлист друга и подпишитесь.",
    },
    no_my_wishlists: {
        en: "You don't have wishlists yet.",
        ru: "У вас пока нет вишлистов.",
    },
    booking_available: {
        en: "Booking is available",
        ru: "Можно забронировать",
    },
    already_booked: {
        en: "Someone already booked this wish before you",
        ru: "Кто-то уже забронировал это желание до вас",
    }
};

function buildDictionary(_locale) {
    const app = {};
    for (let key in translates) {
        const value = translates[key];
        const translate = value[_locale];
        if (!translate) {
            console.warn(`No translation for ${key} in ${_locale}`);
        }
        app[key] = translate;
    }
    return { app };
}

// FE-06: the full dictionary is built synchronously at module load, so SSR and the
// very first client render use real strings instead of raw keys (`app.wishes`, ...).
// Before this, only `app.loading` existed until setupI18n() ran inside onMount.
const dict = {
    en: buildDictionary('en'),
    ru: buildDictionary('ru'),
};
dictionary.set(dict);

function setupI18n({ withLocale } = { withLocale: 'en' }) {
    locale.set(dict[withLocale] ? withLocale : 'en');
}

export { _, setupI18n };
