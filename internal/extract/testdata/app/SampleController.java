package com.example.app;

import java.util.List;
import static java.util.Objects.requireNonNull;

/** 样例控制器。 */
public class SampleController {

    public static final int MAX_PAGE_SIZE = 100;

    private final OrderService service;

    public SampleController(OrderService service) {
        this.service = requireNonNull(service);
    }

    public List<Order> list(int page, int size) {
        return service.list(page, size);
    }

    public void delete(String id, boolean force) throws IllegalStateException {
        service.delete(id, force);
    }

    protected boolean canDelete(String id) {
        return true;
    }

    private void audit(String action) {
    }

    void packagePrivate() {
    }
}
