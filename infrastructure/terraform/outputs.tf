output "website_url" {
  value = "https://${local.full_domain}"
}

output "api_url" {
  value = "https://${local.full_domain}/api"
}

output "s3_bucket" {
  value = aws_s3_bucket.frontend.id
}

output "deploy_bucket" {
  value = aws_s3_bucket.deploy.id
}

output "cloudfront_distribution_id" {
  value = aws_cloudfront_distribution.main.id
}

output "deploy_role_arn" {
  value = aws_iam_role.github_deploy.arn
}

output "instance_id" {
  value = aws_instance.api.id
}

# Consumed by CI/CD. Intentionally contains no IPs, DB host or secrets.
resource "local_file" "deploy_config" {
  filename = "${path.module}/../../deploy-config.json"
  content = jsonencode({
    region                     = var.aws_region
    domain                     = local.full_domain
    api_url                    = "https://${local.full_domain}/api"
    s3_bucket                  = aws_s3_bucket.frontend.id
    cloudfront_distribution_id = aws_cloudfront_distribution.main.id
    deploy_bucket              = aws_s3_bucket.deploy.id
    deploy_role_arn            = aws_iam_role.github_deploy.arn
    instance_name_tag          = local.api_tag
    ssm_prefix                 = local.ssm_prefix
  })
}
