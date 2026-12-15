# ===========================================
# RDS PostgreSQL, restored from the manual snapshot of the deleted instance.
# NOTE: restoring from `secret-santa-db-snapshot` (2026-09-10) KEEPS LAST YEAR'S DATA.
# The snapshot is unencrypted, so first make an encrypted copy (AWS-managed aws/rds key).
# ===========================================

data "aws_kms_alias" "rds" {
  name = "alias/aws/rds"
}

resource "aws_db_snapshot_copy" "encrypted" {
  source_db_snapshot_identifier = "secret-santa-db-snapshot"
  target_db_snapshot_identifier = "secret-santa-db-snapshot-2026-encrypted"
  kms_key_id                    = data.aws_kms_alias.rds.target_key_arn

  tags = { Name = "secret-santa-db-snapshot-2026-encrypted" }

  lifecycle {
    # One-time restore artifact: the provider reports the source as an ARN, which would
    # otherwise show as a spurious replacement.
    ignore_changes = [source_db_snapshot_identifier, shared_accounts]
  }
}

# New name: the old `secret-santa-db-subnet` group is orphaned (deleted VPC) and left alone.
resource "aws_db_subnet_group" "private" {
  name        = "${local.project}-db-private"
  description = "Private subnets for Secret Santa RDS"
  subnet_ids  = aws_subnet.private[*].id

  tags = { Name = "${local.project}-db-private" }
}

resource "aws_security_group" "rds" {
  name        = "${local.project}-rds-sg"
  description = "RDS: PostgreSQL from the API host only"
  vpc_id      = aws_vpc.main.id

  tags = { Name = "${local.project}-rds-sg" }
}

resource "aws_vpc_security_group_ingress_rule" "rds_from_ec2" {
  security_group_id            = aws_security_group.rds.id
  description                  = "PostgreSQL from EC2 SG"
  ip_protocol                  = "tcp"
  from_port                    = 5432
  to_port                      = 5432
  referenced_security_group_id = aws_security_group.ec2.id
}

resource "random_password" "db" {
  length  = 32
  special = false
}

resource "aws_db_instance" "postgres" {
  identifier = "${local.project}-db"

  snapshot_identifier = aws_db_snapshot_copy.encrypted.target_db_snapshot_identifier

  engine         = "postgres"
  engine_version = "15.17" # snapshot version; minor upgrades allowed (no major upgrade)
  instance_class = "db.t4g.micro"

  allocated_storage     = 20
  max_allocated_storage = 50
  storage_type          = "gp3"
  storage_encrypted     = true
  kms_key_id            = data.aws_kms_alias.rds.target_key_arn

  # db_name is inherited from the snapshot ("secret_santa") and not set on restore.
  username = var.db_username # must match the snapshot's MasterUsername
  password = random_password.db.result

  db_subnet_group_name   = aws_db_subnet_group.private.name
  vpc_security_group_ids = [aws_security_group.rds.id]
  publicly_accessible    = false
  multi_az               = false

  backup_retention_period    = 7
  backup_window              = "03:00-04:00"
  maintenance_window         = "Mon:04:00-Mon:05:00"
  auto_minor_version_upgrade = true
  copy_tags_to_snapshot      = true

  deletion_protection = true
  skip_final_snapshot = false
  # Fixed name on purpose: a timestamp()-based name would show a perpetual diff. A second
  # destroy needs a new name (or the old final snapshot deleted first).
  final_snapshot_identifier = "${local.project}-db-final"

  tags = { Name = "${local.project}-db" }

  lifecycle {
    # The snapshot is only the restore source; changing it later must not replace the DB.
    # engine_version drifts upward with auto minor upgrades.
    ignore_changes = [snapshot_identifier, engine_version]
  }
}
