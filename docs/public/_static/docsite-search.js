"use strict";

const form = document.querySelector("form");
const statusMessage = document.querySelector("#status");
const results = document.querySelector("#results");
const pageRoute = /^[A-Za-z0-9_-]+(?:\/[A-Za-z0-9_-]+)*\.html$/;
let index;

form.addEventListener("submit", async (event) => {
    event.preventDefault();
    const query = document.querySelector("#query").value.trim().toLowerCase();
    results.replaceChildren();
    if (!query) {
        statusMessage.textContent = "Enter a search term.";
        return;
    }

    try {
        if (!index) {
            const response = await fetch("searchindex.json");
            if (!response.ok) throw new Error("Search index unavailable");
            index = await response.json();
        }
        const terms = query.split(/\s+/);
        const matches = index.filter(({route, title, text}) =>
            pageRoute.test(route) && terms.every((term) => `${title} ${text}`.toLowerCase().includes(term)));
        for (const {route, title} of matches) {
            const item = document.createElement("li");
            const link = document.createElement("a");
            link.href = `./${route}`;
            link.textContent = title;
            item.append(link);
            results.append(item);
        }
        statusMessage.textContent = `${matches.length} results`;
    } catch {
        statusMessage.textContent = "Search is unavailable.";
    }
});
