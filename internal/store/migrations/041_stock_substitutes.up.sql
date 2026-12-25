-- The foods that count toward a food's keep_in_stock_amount, as the
-- household uses them interchangeably, like firm tofu for extra-firm: any
-- mix of the food and these meets it. They're IDs of the household's
-- foods, checked when set; a deleted one is ignored.
alter table foods
  add column stock_substitute_ids uuid[] not null default '{}';
