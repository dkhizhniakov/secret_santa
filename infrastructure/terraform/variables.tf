variable "aws_region" {
  description = "AWS region for resources"
  type        = string
  default     = "eu-south-2"
}

variable "domain_name" {
  description = "Root domain (must have a Route 53 hosted zone)"
  type        = string
  default     = "dkweb.net"
}

variable "subdomain" {
  description = "Subdomain for the app"
  type        = string
  default     = "santa"
}

variable "db_username" {
  description = "Master username. MUST equal the snapshot's MasterUsername (changing it forces replacement)."
  type        = string
  default     = "santaclaus"
}

variable "letsencrypt_email" {
  description = "Contact e-mail for Let's Encrypt registration (origin certificate)"
  type        = string
}

variable "github_repo" {
  description = "GitHub repository (owner/name) allowed to assume the deploy role from main"
  type        = string
  default     = "dkhizhniakov/secret_santa"
}

locals {
  project     = "secret-santa"
  full_domain = "${var.subdomain}.${var.domain_name}"
  api_domain  = "api.${local.full_domain}"

  # Existing frontend bucket (suffix came from the old, lost random_string state)
  frontend_bucket = "secret-santa-frontend-9g306e3k"
  deploy_bucket   = "secret-santa-deploy-${data.aws_caller_identity.current.account_id}"

  db_name    = "secret_santa"
  ssm_prefix = "/secret-santa/prod"
  api_tag    = "secret-santa-api"
}

data "aws_caller_identity" "current" {}

data "aws_route53_zone" "main" {
  name = var.domain_name
}
