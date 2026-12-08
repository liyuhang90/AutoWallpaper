const AUTO_SLOTS = [
    { key: "dawn", label: "黎明 · 日出前后" },
    { key: "day", label: "白天 · 日间晴朗" },
    { key: "dusk", label: "黄昏 · 日落前后" },
    { key: "night", label: "夜晚 · 日落后" },
    { key: "rain", label: "雨天 · 天气联动" },
    { key: "snow", label: "雪天 · 天气联动" },
];

const MODE_LABELS = {
    auto: "日出日落 + 天气联动",
    custom: "自定义时间表",
};

let currentConfig = null;
let searchTimer = null;

async function init() {
    const data = await window.go.main.App.GetDashboardData();
    await renderAll(data);
}

async function renderAll(data) {
    currentConfig = data.config;

    document.getElementById("cityTitle").textContent = data.city_full_name || currentConfig.city;
    document.getElementById("tempInfo").textContent = `当前气温: ${data.temperature.toFixed(1)}°C`;
    document.getElementById("sunInfo").textContent = `日出: ${data.sunrise || "--:--"} | 日落: ${data.sunset || "--:--"}`;
    document.getElementById("updateTime").textContent = `刷新于: ${data.last_updated || "--:--:--"}`;
    document.getElementById("activeReason").textContent = data.current_reason || "等待配置";

    setModeUI(currentConfig.mode);
    document.getElementById("cityInput").value = currentConfig.city;
    document.getElementById("intervalInput").value = currentConfig.check_interval_minutes || 5;
    document.getElementById("weatherCheck").checked = currentConfig.enable_weather_override;
    document.getElementById("autoStartCheck").checked = !!data.auto_start;

    await renderAutoGrid();
    await renderCustomGrid();
}

function setModeUI(mode) {
    const validMode = mode === "custom" ? "custom" : "auto";
    document.getElementById("modeTrigger").textContent = MODE_LABELS[validMode];

    document.querySelectorAll("#modeMenu .dropdown-item").forEach((el) => {
        el.classList.toggle("active", el.dataset.value === validMode);
    });

    const isCustom = validMode === "custom";
    document.getElementById("autoGrid").classList.toggle("hidden", isCustom);
    document.getElementById("intervalWrap").classList.toggle("hidden", isCustom);
    document.getElementById("weatherCheckWrap").classList.toggle("hidden", isCustom);
    document.getElementById("customGrid").classList.toggle("hidden", !isCustom);
    document.getElementById("addSlotBtn").classList.toggle("hidden", !isCustom);
}

async function triggerCitySearch(keyword) {
    const dropdown = document.getElementById("cityDropdown");
    const kw = keyword.trim();

    dropdown.classList.remove("hidden");

    try {
        const options = await window.go.main.App.SearchCities(kw);
        if (!options || options.length === 0) {
            dropdown.innerHTML = `<div class="dropdown-empty">未找到匹配的省、地级市或县级市</div>`;
            return;
        }

        dropdown.innerHTML = "";
        options.forEach((opt) => {
            const item = document.createElement("div");
            item.className = "dropdown-item";
            if (currentConfig && currentConfig.city === opt.display_name) {
                item.classList.add("active");
            }
            item.innerHTML = `
        <span>${opt.display_name}</span>
        <span class="city-coords">${opt.latitude.toFixed(2)}, ${opt.longitude.toFixed(2)}</span>
      `;
            item.onclick = () => {
                currentConfig.city = opt.display_name;
                currentConfig.lat = opt.latitude;
                currentConfig.lon = opt.longitude;
                document.getElementById("cityInput").value = opt.display_name;
                dropdown.classList.add("hidden");
            };
            dropdown.appendChild(item);
        });
    } catch (err) {
        dropdown.innerHTML = `<div class="dropdown-empty">搜索出错</div>`;
    }
}

async function renderAutoGrid() {
    const container = document.getElementById("autoGrid");
    const cards = [];

    for (const item of AUTO_SLOTS) {
        const imgPath = currentConfig.wallpapers[item.key] || "";
        const previewUrl = imgPath ? await window.go.main.App.GetImagePreview(imgPath) : "";

        const card = document.createElement("div");
        card.className = "slot-card";
        card.innerHTML = `
      <div class="slot-header">
        <span>${item.label}</span>
        <button class="btn btn-glass btn-sm">选择图片</button>
      </div>
      <div class="preview-box">
        ${previewUrl ? `<img src="${previewUrl}" />` : "未选择壁纸"}
      </div>
    `;

        card.querySelector("button").onclick = async () => {
            const selected = await window.go.main.App.SelectImageFile();
            if (selected) {
                currentConfig.wallpapers[item.key] = selected;
                await renderAutoGrid();
            }
        };
        cards.push(card);
    }

    container.replaceChildren(...cards);
}

function closeAllTimePickers() {
    document.querySelectorAll(".glass-time-picker.open").forEach((el) => {
        el.classList.remove("open");
        el.querySelector(".glass-time-popover").classList.add("hidden");
        const parentCard = el.closest(".slot-card");
        if (parentCard) parentCard.classList.remove("picker-active");
    });
}

function createGlassTimePicker(slotIndex, initialTime) {
    const [rawH = "07", rawM = "00"] = (initialTime || "07:00").split(":");
    let selectedH = rawH.padStart(2, "0");
    let selectedM = rawM.padStart(2, "0");

    const picker = document.createElement("div");
    picker.className = "glass-time-picker";

    const trigger = document.createElement("div");
    trigger.className = "glass-time-trigger";
    trigger.innerHTML = `
    <span class="time-text">${selectedH}:${selectedM}</span>
    <svg class="time-clock-icon" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
      <circle cx="12" cy="12" r="10"></circle>
      <polyline points="12 6 12 12 16 14"></polyline>
    </svg>
  `;

    const popover = document.createElement("div");
    popover.className = "glass-time-popover hidden";

    const hourCol = document.createElement("div");
    hourCol.className = "time-col";

    const divider = document.createElement("div");
    divider.className = "time-col-divider";

    const minCol = document.createElement("div");
    minCol.className = "time-col";

    const syncTime = () => {
        const formatted = `${selectedH}:${selectedM}`;
        currentConfig.custom_schedule[slotIndex].start_time = formatted;
        trigger.querySelector(".time-text").textContent = formatted;
    };

    for (let h = 0; h < 24; h++) {
        const val = String(h).padStart(2, "0");
        const opt = document.createElement("div");
        opt.className = "time-option" + (val === selectedH ? " active" : "");
        opt.dataset.val = val;
        opt.textContent = val;
        opt.onclick = (e) => {
            e.stopPropagation();
            selectedH = val;
            hourCol.querySelectorAll(".time-option").forEach((n) => n.classList.toggle("active", n.dataset.val === val));
            syncTime();
        };
        hourCol.appendChild(opt);
    }

    for (let m = 0; m < 60; m++) {
        const val = String(m).padStart(2, "0");
        const opt = document.createElement("div");
        opt.className = "time-option" + (val === selectedM ? " active" : "");
        opt.dataset.val = val;
        opt.textContent = val;
        opt.onclick = (e) => {
            e.stopPropagation();
            selectedM = val;
            minCol.querySelectorAll(".time-option").forEach((n) => n.classList.toggle("active", n.dataset.val === val));
            syncTime();
        };
        minCol.appendChild(opt);
    }

    popover.appendChild(hourCol);
    popover.appendChild(divider);
    popover.appendChild(minCol);

    popover.onclick = (e) => e.stopPropagation();

    // 点击时间框内的任意位置均可打开/关闭面板
    trigger.onclick = (e) => {
        e.stopPropagation();
        const wasOpen = picker.classList.contains("open");
        closeAllTimePickers();
        document.getElementById("modeMenu").classList.add("hidden");
        document.getElementById("modeDropdownWrap").classList.remove("open");
        document.getElementById("cityDropdown").classList.add("hidden");

        if (!wasOpen) {
            picker.classList.add("open");
            popover.classList.remove("hidden");
            const parentCard = picker.closest(".slot-card");
            if (parentCard) parentCard.classList.add("picker-active");

            const activeH = hourCol.querySelector(".time-option.active");
            const activeM = minCol.querySelector(".time-option.active");
            if (activeH) hourCol.scrollTop = activeH.offsetTop - 70;
            if (activeM) minCol.scrollTop = activeM.offsetTop - 70;
        }
    };

    picker.appendChild(trigger);
    picker.appendChild(popover);
    return picker;
}

async function renderCustomGrid() {
    const container = document.getElementById("customGrid");
    const cards = [];

    for (let i = 0; i < currentConfig.custom_schedule.length; i++) {
        const slot = currentConfig.custom_schedule[i];
        const previewUrl = slot.image ? await window.go.main.App.GetImagePreview(slot.image) : "";

        const card = document.createElement("div");
        card.className = "slot-card";

        const header = document.createElement("div");
        header.className = "slot-header";

        const timePicker = createGlassTimePicker(i, slot.start_time);

        const actions = document.createElement("div");
        actions.style.cssText = "display: flex; gap: 6px;";
        actions.innerHTML = `
      <button class="btn btn-glass btn-sm pick-btn">选图</button>
      <button class="btn btn-glass btn-sm del-btn" style="color: #fda4af;">删</button>
    `;

        header.appendChild(timePicker);
        header.appendChild(actions);

        const preview = document.createElement("div");
        preview.className = "preview-box";
        preview.innerHTML = previewUrl ? `<img src="${previewUrl}" />` : "未选择壁纸";

        card.appendChild(header);
        card.appendChild(preview);

        actions.querySelector(".pick-btn").onclick = async () => {
            const selected = await window.go.main.App.SelectImageFile();
            if (selected) {
                currentConfig.custom_schedule[i].image = selected;
                await renderCustomGrid();
            }
        };
        actions.querySelector(".del-btn").onclick = async () => {
            currentConfig.custom_schedule.splice(i, 1);
            await renderCustomGrid();
        };
        cards.push(card);
    }

    container.replaceChildren(...cards);
}

window.addEventListener("DOMContentLoaded", () => {
    // 定制液态玻璃模式下拉框交互
    const modeWrap = document.getElementById("modeDropdownWrap");
    const modeTrigger = document.getElementById("modeTrigger");
    const modeMenu = document.getElementById("modeMenu");

    modeTrigger.onclick = (e) => {
        e.stopPropagation();
        const isOpen = !modeMenu.classList.contains("hidden");
        closeAllTimePickers();
        modeMenu.classList.toggle("hidden", isOpen);
        modeWrap.classList.toggle("open", !isOpen);
        document.getElementById("cityDropdown").classList.add("hidden");
    };

    modeMenu.querySelectorAll(".dropdown-item").forEach((item) => {
        item.onclick = () => {
            const val = item.dataset.value;
            currentConfig.mode = val;
            setModeUI(val);
            modeMenu.classList.add("hidden");
            modeWrap.classList.remove("open");
        };
    });

    // 地区搜索下拉框交互
    const cityInput = document.getElementById("cityInput");
    const cityDropdown = document.getElementById("cityDropdown");

    cityInput.addEventListener("input", (e) => {
        clearTimeout(searchTimer);
        searchTimer = setTimeout(() => {
            triggerCitySearch(e.target.value);
        }, 200);
    });

    cityInput.addEventListener("focus", () => {
        cityInput.select();
        closeAllTimePickers();
        modeMenu.classList.add("hidden");
        modeWrap.classList.remove("open");
        triggerCitySearch("");
    });

    document.addEventListener("click", (e) => {
        if (!document.getElementById("cityCombobox").contains(e.target)) {
            cityDropdown.classList.add("hidden");
        }
        if (!modeWrap.contains(e.target)) {
            modeMenu.classList.add("hidden");
            modeWrap.classList.remove("open");
        }
        if (!e.target.closest(".glass-time-picker")) {
            closeAllTimePickers();
        }
    });

    // 轮询时间步进器按钮
    const intervalInput = document.getElementById("intervalInput");
    document.getElementById("intervalDecBtn").onclick = () => {
        const val = Math.max(1, (parseInt(intervalInput.value, 10) || 5) - 1);
        intervalInput.value = val;
    };
    document.getElementById("intervalIncBtn").onclick = () => {
        const val = Math.min(120, (parseInt(intervalInput.value, 10) || 5) + 1);
        intervalInput.value = val;
    };

    // 自动定位按钮
    const locateBtn = document.getElementById("locateBtn");
    locateBtn.onclick = async () => {
        locateBtn.disabled = true;
        locateBtn.textContent = "定位中...";
        try {
            const opt = await window.go.main.App.AutoLocateCity();
            currentConfig.city = opt.display_name;
            currentConfig.lat = opt.latitude;
            currentConfig.lon = opt.longitude;
            cityInput.value = opt.display_name;
            locateBtn.textContent = "✓ 已定位";
            setTimeout(() => {
                locateBtn.textContent = "📍 自动定位";
            }, 1500);
        } catch (err) {
            locateBtn.textContent = "定位失败";
            setTimeout(() => {
                locateBtn.textContent = "📍 自动定位";
            }, 2000);
        } finally {
            locateBtn.disabled = false;
        }
    };

    // 开机自启开关
    const autoStartCheck = document.getElementById("autoStartCheck");
    autoStartCheck.onchange = async (e) => {
        const enabled = e.target.checked;
        try {
            await window.go.main.App.SetAutoStart(enabled);
        } catch (err) {
            e.target.checked = !enabled;
        }
    };

    document.getElementById("addSlotBtn").onclick = async () => {
        currentConfig.custom_schedule.push({ start_time: "12:00", image: "" });
        await renderCustomGrid();
    };

    document.getElementById("refreshBtn").onclick = init;

    document.getElementById("saveBtn").onclick = async () => {
        currentConfig.check_interval_minutes = parseInt(document.getElementById("intervalInput").value, 10) || 5;
        currentConfig.enable_weather_override = document.getElementById("weatherCheck").checked;

        const btn = document.getElementById("saveBtn");
        btn.textContent = "应用中...";
        const updated = await window.go.main.App.SaveAndApply(currentConfig);
        await renderAll(updated);
        btn.textContent = "保存并立即应用";
    };

    if (window.runtime && window.runtime.EventsOn) {
        window.runtime.EventsOn("dashboard-updated", (data) => {
            renderAll(data);
        });
    }

    init();
});