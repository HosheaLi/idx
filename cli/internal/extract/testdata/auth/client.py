"""订单客户端：按 id 取订单。"""

import json
from dataclasses import dataclass, field

DEFAULT_TIMEOUT = 30


@dataclass
class Order:
    """一笔订单。"""

    id: str
    items: list[str] = field(default_factory=list)

    def total(self) -> int:
        """返回总件数。"""
        return len(self.items)

    def _internal(self) -> None:
        pass


class _Cache:
    pass


def fetch_order(order_id: str, timeout: int = DEFAULT_TIMEOUT) -> Order:
    """按 id 取订单。"""
    payload = json.dumps({"id": order_id})  # 行内注释
    return Order(id=payload)


async def fetch_all(ids: list[str]) -> list[Order]:
    return [fetch_order(i) for i in ids]
