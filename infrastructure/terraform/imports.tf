# Existing resources adopted into state (state of the old config was lost).
# The plan must show these as imports + in-place updates only, never replace/destroy.

import {
  to = aws_s3_bucket.frontend
  id = "secret-santa-frontend-9g306e3k"
}

import {
  to = aws_s3_bucket_public_access_block.frontend
  id = "secret-santa-frontend-9g306e3k"
}

import {
  to = aws_s3_bucket_policy.frontend
  id = "secret-santa-frontend-9g306e3k"
}

import {
  to = aws_s3_bucket_cors_configuration.frontend
  id = "secret-santa-frontend-9g306e3k"
}

import {
  to = aws_s3_bucket_server_side_encryption_configuration.frontend
  id = "secret-santa-frontend-9g306e3k"
}

import {
  to = aws_cloudfront_distribution.main
  id = "E2NU8JHD1R89VM"
}

import {
  to = aws_cloudfront_origin_access_control.frontend
  id = "E1O0ZMPR5SEV1L"
}

import {
  to = aws_acm_certificate.main
  id = "arn:aws:acm:us-east-1:027953280904:certificate/07d6d9c1-b144-488c-8b42-b17224e61627"

  provider = aws.us_east_1
}

# Route53 record ID format: ZONEID_name_TYPE
import {
  to = aws_route53_record.cert_validation
  id = "Z0646873HPMWADECDM94__764b14735984ef05d2192b73751a3a52.santa.dkweb.net_CNAME"
}

import {
  to = aws_route53_record.main
  id = "Z0646873HPMWADECDM94_santa.dkweb.net_A"
}

import {
  to = aws_route53_record.api
  id = "Z0646873HPMWADECDM94_api.santa.dkweb.net_A"
}

import {
  to = aws_eip.api
  id = "eipalloc-0d71e5996b005bb62"
}
