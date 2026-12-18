UPDATE public.users
SET phone = NULL
WHERE phone IS NOT NULL
  AND TRIM(phone) = '';