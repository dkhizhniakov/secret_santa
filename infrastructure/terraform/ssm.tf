# Non-secret runtime config for the API container (read by the deploy pipeline).
# DB_PASSWORD is generated and owned by Terraform (below). The other secrets (JWT_SECRET,
# ENCRYPTION_KEY, GOOGLE_*, TELEGRAM_BOT_TOKEN, YANDEX_*, VK_*) are NOT managed here: CI writes them as SecureString under the same prefix.
# DB sslmode is derived by the app from ENV=production (-> require), so no DB_SSLMODE.

locals {
  app_config = {
    ENV          = "production"
    DB_HOST      = aws_db_instance.postgres.address
    DB_PORT      = tostring(aws_db_instance.postgres.port)
    DB_NAME      = local.db_name
    DB_USER      = var.db_username
    S3_BUCKET    = aws_s3_bucket.frontend.id
    AWS_REGION   = var.aws_region
    CORS_ORIGINS = "https://${local.full_domain}"
    BASE_URL     = "https://${local.full_domain}"
    SERVER_URL   = "https://${local.full_domain}"
  }
}

resource "aws_ssm_parameter" "app_config" {
  for_each = local.app_config

  name  = "${local.ssm_prefix}/${each.key}"
  type  = "String"
  value = each.value
}

# RDS master password: generated once by Terraform, kept in state (encrypted S3 backend) and
# mirrored to SSM for the app. CI no longer writes DB_PASSWORD.
resource "aws_ssm_parameter" "db_password" {
  name   = "${local.ssm_prefix}/DB_PASSWORD"
  type   = "SecureString"
  key_id = data.aws_kms_alias.ssm.target_key_arn
  value  = random_password.db.result
}
