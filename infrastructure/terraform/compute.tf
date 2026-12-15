# ===========================================
# EC2 (API host): nginx (TLS, origin check) -> docker container on 127.0.0.1:8080
# No SSH / no key pair: access via SSM Session Manager only.
# ===========================================

data "aws_ec2_managed_prefix_list" "cloudfront" {
  name = "com.amazonaws.global.cloudfront.origin-facing"
}

resource "aws_security_group" "ec2" {
  name        = "${local.project}-ec2-sg"
  description = "API host: HTTPS from CloudFront only"
  vpc_id      = aws_vpc.main.id

  tags = { Name = "${local.project}-ec2-sg" }
}

resource "aws_vpc_security_group_ingress_rule" "ec2_https_cloudfront" {
  security_group_id = aws_security_group.ec2.id
  description       = "HTTPS from CloudFront origin-facing IPs"
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
  prefix_list_id    = data.aws_ec2_managed_prefix_list.cloudfront.id
}

resource "aws_vpc_security_group_egress_rule" "ec2_all" {
  security_group_id = aws_security_group.ec2.id
  description       = "All outbound"
  ip_protocol       = "-1"
  cidr_ipv4         = "0.0.0.0/0"
}

data "aws_ami" "ubuntu" {
  most_recent = true
  owners      = ["099720109477"] # Canonical

  filter {
    name   = "name"
    values = ["ubuntu/images/hvm-ssd-gp3/ubuntu-noble-24.04-amd64-server-*"]
  }

  filter {
    name   = "virtualization-type"
    values = ["hvm"]
  }
}

# Shared secret: CloudFront adds it as X-Origin-Verify, nginx rejects requests without it.
resource "random_password" "origin_secret" {
  length  = 40
  special = false
}

resource "aws_instance" "api" {
  ami                    = data.aws_ami.ubuntu.id
  instance_type          = "t3.small"
  subnet_id              = aws_subnet.public[0].id
  vpc_security_group_ids = [aws_security_group.ec2.id]
  iam_instance_profile   = aws_iam_instance_profile.ec2.name

  metadata_options {
    http_endpoint = "enabled"
    http_tokens   = "required" # IMDSv2 only
    # hop limit 2 so the app container (docker bridge) can reach the instance role credentials
    http_put_response_hop_limit = 2
  }

  root_block_device {
    volume_size = 20
    volume_type = "gp3"
    encrypted   = true
  }

  # Contains the origin secret -> sensitive (hidden in plan output).
  user_data = templatefile("${path.module}/templates/user_data.sh.tftpl", {
    api_domain        = local.api_domain
    letsencrypt_email = var.letsencrypt_email
    origin_secret     = random_password.origin_secret.result
  })
  user_data_replace_on_change = false

  # user_data needs outbound internet on first boot (apt, certbot, AWS CLI)
  depends_on = [
    aws_internet_gateway.main,
    aws_route_table_association.public,
  ]

  tags = { Name = local.api_tag }

  lifecycle {
    ignore_changes = [ami]
  }
}

# Existing Elastic IP (imported, see imports.tf)
resource "aws_eip" "api" {
  domain = "vpc"

  tags = { Name = "${local.project}-eip" }

  lifecycle {
    prevent_destroy = true
  }
}

resource "aws_eip_association" "api" {
  allocation_id = aws_eip.api.id
  instance_id   = aws_instance.api.id

  depends_on = [aws_internet_gateway.main]
}
