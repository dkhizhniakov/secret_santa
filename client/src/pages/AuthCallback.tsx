import { safeRedirect } from "../utils/safeRedirect";
import React, { useEffect } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import { useTranslation } from "react-i18next";
import { Box, CircularProgress, Typography } from "@mui/material";
import { useAuth } from "../context/AuthContext";

const KNOWN_ERRORS = new Set([
  "no_code",
  "invalid_state",
  "exchange_failed",
  "userinfo_failed",
  "db_error",
  "telegram_failed",
  "vk_failed",
  "no_token",
  "unknown",
]);

const AuthCallback: React.FC = () => {
  const navigate = useNavigate();
  const { t } = useTranslation();
  const [searchParams] = useSearchParams();
  const { setToken } = useAuth();

  useEffect(() => {
    const token = searchParams.get("token");
    const error = searchParams.get("error");
    const redirect = searchParams.get("redirect");

    if (error) {
      navigate(`/login?error=${encodeURIComponent(KNOWN_ERRORS.has(error) ? error : "unknown")}`);
      return;
    }

    if (token) {
      setToken(token);
      // Используем redirect из URL параметра или sessionStorage
      const redirectUrl =
        redirect || sessionStorage.getItem("redirectAfterLogin");
      sessionStorage.removeItem("redirectAfterLogin");
      navigate(safeRedirect(redirectUrl));
    } else {
      navigate("/login?error=no_token");
    }
  }, [searchParams, navigate, setToken]);

  return (
    <Box
      sx={{
        minHeight: "100vh",
        display: "flex",
        flexDirection: "column",
        alignItems: "center",
        justifyContent: "center",
        background: "linear-gradient(135deg, #c41e3a 0%, #165b33 100%)",
      }}
    >
      <CircularProgress sx={{ color: "white", mb: 2 }} />
      <Typography color="white">{t("login.authenticating")}</Typography>
    </Box>
  );
};

export default AuthCallback;
