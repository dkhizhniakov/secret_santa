// Утилиты для работы со странами
import { createElement, type CSSProperties, type ReactElement } from "react";
import getUnicodeFlagIcon from "country-flag-icons/unicode";
import i18n from "../i18n/config";

/**
 * Получает React компонент флага страны (unicode emoji, без тяжёлых SVG-компонентов)
 */
export const getCountryFlagComponent = (
  countryCode: string
): ((props: { style?: CSSProperties }) => ReactElement) | null => {
  const code = countryCode?.toUpperCase();
  if (!code || !/^[A-Z]{2}$/.test(code)) return null;
  const emoji = getUnicodeFlagIcon(code);
  return ({ style }) =>
    createElement(
      "span",
      {
        role: "img",
        "aria-label": code,
        style: {
          display: "inline-block",
          lineHeight: "16px",
          fontSize: "16px",
          textAlign: "center",
          ...style,
        },
      },
      emoji
    );
};

/**
 * Получает название страны используя Intl.DisplayNames
 */
export const getCountryName = (countryCode: string, lang?: string): string => {
  try {
    // Используем текущий язык интерфейса если не указан явно
    const displayLang = lang || i18n.language || "en";
    const regionNames = new Intl.DisplayNames([displayLang], {
      type: "region",
    });
    return regionNames.of(countryCode) || countryCode;
  } catch {
    return countryCode;
  }
};

/**
 * Получает название страны на языке текущего интерфейса (из i18next)
 */
export const getCountryNativeName = (countryCode: string): string => {
  return getCountryName(countryCode, i18n.language);
};

/**
 * Получает название страны на английском
 */
export const getCountryEnglishName = (countryCode: string): string => {
  return getCountryName(countryCode, "en");
};
