def test_sterling_is_the_base(rates):
    assert rates["gbp"] == 1.0


def test_every_rate_is_positive(rates):
    assert all(r > 0 for r in rates.values())
