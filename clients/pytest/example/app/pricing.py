from app.settings import TAX


def with_tax(net: float) -> float:
    return round(net * (1 + TAX), 2)


def discount(net: float, percent: float) -> float:
    return round(net * (1 - percent / 100), 2)
