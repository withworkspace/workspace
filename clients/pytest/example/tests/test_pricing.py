from app.pricing import discount, with_tax


def test_tax_is_added():
    assert with_tax(100) == 120.0


def test_tax_rounds_to_pence():
    assert with_tax(0.99) == 1.19


def test_discount():
    assert discount(80, 25) == 60.0
