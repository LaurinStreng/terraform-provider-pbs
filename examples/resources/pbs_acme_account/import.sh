# ACME accounts are imported by their name.
# eab_kid and eab_hmac_key are not imported; PBS never returns them.
terraform import pbs_acme_account.letsencrypt letsencrypt
