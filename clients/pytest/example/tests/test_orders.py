from app.orders import add_order, orders_of


def test_an_order_is_kept_with_its_gross(db):
    add_order(db, "ana", 100)
    assert orders_of(db, "ana") == [(100.0, 120.0)]


def test_each_test_has_a_database_of_its_own(db):
    assert orders_of(db, "ana") == []


def test_orders_are_by_customer(db):
    add_order(db, "ana", 10)
    add_order(db, "brendan", 20)
    assert orders_of(db, "brendan") == [(20.0, 24.0)]
